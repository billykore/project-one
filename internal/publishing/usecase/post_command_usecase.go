package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	featureflagdomain "github.com/billykore/project-one/internal/featureflags/domain"
	notificationdomain "github.com/billykore/project-one/internal/notifications/domain"
	"github.com/billykore/project-one/internal/pkg/auth"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
)

const (
	postNotificationTopic = "notifications"
	postCreationFlag      = "post-creation"
	// postImagesFlag gates attaching new images; reading and removing never consult it.
	postImagesFlag = "post-images"
)

type postCommandUseCase struct {
	postRepo  ports.PostCommandRepository
	likeRepo  ports.LikeRepository
	userRepo  ports.UserLookup
	publisher pkgports.Publisher
	log       pkgports.Logger
	evaluator ports.FeatureEvaluator
	metrics   ports.MediaMetrics
}

func NewPostCommandUseCase(postRepo ports.PostCommandRepository, likeRepo ports.LikeRepository, userRepo ports.UserLookup, publisher pkgports.Publisher, log pkgports.Logger, evaluator ports.FeatureEvaluator, metrics ports.MediaMetrics) ports.PostCommandUseCase {
	if postRepo == nil || likeRepo == nil || userRepo == nil || publisher == nil || log == nil || evaluator == nil || metrics == nil {
		panic("NewPostCommandUseCase: dependencies must not be nil")
	}
	return &postCommandUseCase{postRepo: postRepo, likeRepo: likeRepo, userRepo: userRepo, publisher: publisher, log: log, evaluator: evaluator, metrics: metrics}
}

// featureEnabled treats an unknown flag as disabled, its declared safe default.
func (uc *postCommandUseCase) featureEnabled(ctx context.Context, key, username string) bool {
	decision := uc.evaluator.Evaluate(ctx, key, username)
	return decision.Source != featureflagdomain.SourceUnknown && decision.Enabled
}

// rejectImages records an image-related refusal with a bounded reason and returns err.
func (uc *postCommandUseCase) rejectImages(err error) error {
	if reason, ok := domain.AttachReasonFor(err); ok {
		uc.metrics.ObserveAttachRejection(reason)
	}
	return err
}

// applyImages sets the desired images on post and checks the post-images flag
// only when the change attaches a new upload (FR-028): removing, reordering,
// and re-describing images never depend on the flag.
func (uc *postCommandUseCase) applyImages(ctx context.Context, user *auth.Principal, post *domain.Post, desired []domain.ImageSlot) error {
	added, err := post.SetImages(desired)
	if err != nil {
		return uc.rejectImages(err)
	}
	if len(added) > 0 && !uc.featureEnabled(ctx, postImagesFlag, user.Username) {
		return uc.rejectImages(domain.ErrPostImagesDisabled)
	}
	return nil
}

func (uc *postCommandUseCase) CreatePost(ctx context.Context, user *auth.Principal, input domain.NewPostInput) (*domain.Post, error) {
	if !uc.featureEnabled(ctx, postCreationFlag, user.Username) {
		return nil, problem.ErrFeatureDisabled
	}
	post := &domain.Post{UserID: user.ID, Username: user.Username, Title: input.Title, Content: input.Content, Tags: input.Tags}
	if len(input.Images) > 0 {
		if err := uc.applyImages(ctx, user, post, input.Images); err != nil {
			return nil, err
		}
	}
	if err := post.Validate(); err != nil {
		return nil, uc.rejectImages(err)
	}
	// The post row and every image attachment commit together or not at all (FR-008).
	err := pkgports.InTransaction(ctx, uc.publisher, func(txCtx context.Context) error {
		return uc.postRepo.Save(txCtx, post)
	})
	if errors.Is(err, domain.ErrImageUploadUnavailable) {
		return nil, uc.rejectImages(err)
	}
	if err != nil {
		uc.log.Error(ctx, "failed to create post", "username", user.Username, "error", err)
		return nil, fmt.Errorf("create post: %w", problem.ErrRepositoryFailure)
	}
	uc.log.Info(ctx, "post created successfully", "postID", post.ID, "username", user.Username)
	return post, nil
}

// UpdatePost edits the user's own post. Load (which locks the post row),
// the edit, and Save run in one transaction, so concurrent edits serialize
// and an edit that fails changes nothing (FR-025). input.Images == nil keeps
// the current images; otherwise it is the complete desired list.
func (uc *postCommandUseCase) UpdatePost(ctx context.Context, user *auth.Principal, postID int, input domain.PostUpdateInput) (*domain.Post, error) {
	if postID <= 0 {
		return nil, domain.ErrInvalidPost
	}
	var updated *domain.Post
	err := pkgports.InTransaction(ctx, uc.publisher, func(txCtx context.Context) error {
		post, err := uc.postRepo.Load(txCtx, postID)
		if err != nil {
			return fmt.Errorf("get post for update: %w", err)
		}
		if post.UserID != user.ID {
			return domain.ErrPostNotOwned
		}
		post.Update(input.Title, input.Content)
		if input.Images != nil {
			if err := uc.applyImages(txCtx, user, post, *input.Images); err != nil {
				return err
			}
			if err := post.Validate(); err != nil {
				return uc.rejectImages(err)
			}
		}
		if err := uc.postRepo.Save(txCtx, post); err != nil {
			if errors.Is(err, domain.ErrImageUploadUnavailable) {
				return uc.rejectImages(err)
			}
			return fmt.Errorf("update post: %w", err)
		}
		updated = post
		return nil
	})
	if err != nil {
		return nil, err
	}
	uc.log.Info(ctx, "post updated successfully", "postID", postID, "userID", user.ID)
	return updated, nil
}

// DeletePost soft-deletes the user's own post and removes its images in the
// same transaction.
func (uc *postCommandUseCase) DeletePost(ctx context.Context, userID int, postID int) error {
	if postID <= 0 {
		return domain.ErrInvalidPost
	}
	err := pkgports.InTransaction(ctx, uc.publisher, func(txCtx context.Context) error {
		post, err := uc.postRepo.Load(txCtx, postID)
		if err != nil {
			return fmt.Errorf("get post for delete: %w", err)
		}
		if post.UserID != userID {
			return domain.ErrPostNotOwned
		}
		if err := uc.postRepo.Delete(txCtx, post); err != nil {
			uc.log.Error(ctx, "failed to delete post", "postID", postID, "error", err)
			return fmt.Errorf("delete post: %w", problem.ErrRepositoryFailure)
		}
		return nil
	})
	if err != nil {
		return err
	}
	uc.log.Info(ctx, "post deleted successfully", "postID", postID, "userID", userID)
	return nil
}

func (uc *postCommandUseCase) LikePost(ctx context.Context, postID int, actor *auth.Principal) (int, error) {
	if postID <= 0 {
		return 0, domain.ErrInvalidPostID
	}
	if actor == nil || actor.ID <= 0 {
		return 0, problem.ErrInvalidUsername
	}
	post, err := uc.postRepo.Load(ctx, postID)
	if err != nil {
		if errors.Is(err, domain.ErrPostNotFound) {
			return 0, err
		}
		uc.log.Error(ctx, "failed to verify post existence for like", "postID", postID, "error", err)
		return 0, fmt.Errorf("verify post existence: %w", err)
	}
	var likeCount int
	var changed bool
	err = pkgports.InTransaction(ctx, uc.publisher, func(txCtx context.Context) error {
		var setErr error
		likeCount, changed, setErr = uc.likeRepo.SetLiked(txCtx, postID, actor.ID, true)
		if setErr != nil {
			return setErr
		}
		if changed && post.UserID != actor.ID {
			return uc.publishLikeNotification(txCtx, post, actor)
		}
		return nil
	})
	if err != nil {
		uc.log.Error(ctx, "failed to set like state", "postID", postID, "userID", actor.ID, "error", err)
		return 0, fmt.Errorf("set like state: %w", err)
	}
	post.LikeCount = likeCount
	if !changed {
		return likeCount, nil
	}
	uc.log.Info(ctx, "post liked successfully", "postID", postID, "userID", actor.ID)
	return likeCount, nil
}

func (uc *postCommandUseCase) UnlikePost(ctx context.Context, postID int, actor *auth.Principal) (int, error) {
	if postID <= 0 {
		return 0, domain.ErrInvalidPost
	}
	if actor == nil || actor.ID <= 0 {
		return 0, problem.ErrInvalidUsername
	}
	post, err := uc.postRepo.Load(ctx, postID)
	if err != nil {
		if errors.Is(err, domain.ErrPostNotFound) {
			return 0, err
		}
		uc.log.Error(ctx, "failed to get post for unlike", "postID", postID, "error", err)
		return 0, fmt.Errorf("get post for unlike: %w", err)
	}
	likeCount, changed, err := uc.likeRepo.SetLiked(ctx, postID, actor.ID, false)
	if err != nil {
		uc.log.Error(ctx, "failed to set like state", "postID", postID, "userID", actor.ID, "error", err)
		return 0, fmt.Errorf("set like state: %w", err)
	}
	post.LikeCount = likeCount
	if !changed {
		return likeCount, nil
	}
	uc.log.Info(ctx, "post unliked successfully", "postID", postID, "userID", actor.ID)
	return likeCount, nil
}

func (uc *postCommandUseCase) publishLikeNotification(ctx context.Context, post *domain.Post, actor *auth.Principal) error {
	owner, err := uc.userRepo.GetUserByID(ctx, post.UserID)
	if err != nil {
		uc.log.Error(ctx, "failed to resolve post owner for like notification", "userID", post.UserID, "error", err)
		return nil
	}
	if owner == nil {
		return nil
	}
	notification := notificationdomain.Notification{UserID: owner.ID, ActorID: actor.ID, Type: notificationdomain.NotificationTypeLike, PostID: post.ID, ActorUsername: actor.Username, CreatedAt: time.Now().UTC()}
	event := notificationdomain.NotificationEvent{EventID: fmt.Sprintf("backend-%d", time.Now().UnixNano()), SchemaVersion: notificationdomain.NotificationEventSchemaVersion, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), Notification: notification}
	payload, err := json.Marshal(event)
	if err != nil {
		uc.log.Error(ctx, "failed to marshal like notification", "error", err)
		return fmt.Errorf("marshal like notification: %w", err)
	}
	if err := uc.publisher.Publish(ctx, pkgports.Event{Topic: postNotificationTopic, Key: fmt.Sprintf("user:%d", owner.ID), Payload: payload, Metadata: map[string]string{"event_id": event.EventID, "schema_version": event.SchemaVersion, "timestamp": event.Timestamp}}); err != nil {
		uc.log.Error(ctx, "failed to publish like notification", "error", err)
		return fmt.Errorf("enqueue like notification: %w", err)
	}
	return nil
}
