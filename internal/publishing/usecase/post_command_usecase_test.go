package usecase

import (
	"context"
	"errors"
	"testing"

	featureflagdomain "github.com/billykore/project-one/internal/featureflags/domain"
	"github.com/billykore/project-one/internal/pkg/auth"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestPostCommandUseCase_CreatePost(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostCommandRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockUserRepo := mocks.NewMockUserLookup(ctrl)
	mockPublisher := mocks.NewMockPublisher(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	mockEvaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	svc := NewPostCommandUseCase(mockRepo, mockLikeRepo, mockUserRepo, mockPublisher, mockLog, mockEvaluator, noopMediaMetrics{})

	ctx := context.Background()
	user := &auth.Principal{ID: 42, Username: "testuser"}
	title := "Test Title"
	content := "Test Content"
	tags := []string{"tag1", "tag2"}

	t.Run("success", func(t *testing.T) {
		mockRepo.EXPECT().
			Save(ctx, gomock.Any()).
			DoAndReturn(func(ctx context.Context, post *domain.Post) error {
				assert.Equal(t, user.ID, post.UserID)
				assert.Equal(t, user.Username, post.Username)
				post.ID = 1
				return nil
			})
		mockLog.EXPECT().Info(ctx, "post created successfully", "postID", gomock.Any(), "username", user.Username)
		mockEvaluator.EXPECT().Evaluate(ctx, "post-creation", user.Username).Return(featureflagdomain.FeatureFlagDecision{Key: "post-creation", Enabled: true, Source: featureflagdomain.SourceEnabledAll})

		post, err := svc.CreatePost(ctx, user, domain.NewPostInput{Title: title, Content: content, Tags: tags})

		assert.NoError(t, err)
		assert.NotNil(t, post)
		assert.Equal(t, 1, post.ID)
		assert.Equal(t, title, post.Title)
		assert.Equal(t, user.Username, post.Username)
	})

	t.Run("repository error", func(t *testing.T) {
		mockRepo.EXPECT().
			Save(ctx, gomock.Any()).
			Return(errors.New("db error"))
		mockLog.EXPECT().Error(ctx, "failed to create post", "username", user.Username, "error", gomock.Any())
		mockEvaluator.EXPECT().Evaluate(ctx, "post-creation", user.Username).Return(featureflagdomain.FeatureFlagDecision{Key: "post-creation", Enabled: true, Source: featureflagdomain.SourceEnabledAll})

		post, err := svc.CreatePost(ctx, user, domain.NewPostInput{Title: title, Content: content, Tags: tags})

		assert.Error(t, err)
		assert.Nil(t, post)
		assert.True(t, errors.Is(err, problem.ErrRepositoryFailure))
	})
}

func TestPostCommandUseCase_CreatePost_RejectsUnknownFeatureFlag(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockRepo := mocks.NewMockPostCommandRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockUserRepo := mocks.NewMockUserLookup(ctrl)
	mockPublisher := mocks.NewMockPublisher(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	mockEvaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	mockEvaluator.EXPECT().Evaluate(gomock.Any(), "post-creation", "testuser").Return(featureflagdomain.FeatureFlagDecision{Source: featureflagdomain.SourceUnknown})

	svc := NewPostCommandUseCase(mockRepo, mockLikeRepo, mockUserRepo, mockPublisher, mockLog, mockEvaluator, noopMediaMetrics{})
	post, err := svc.CreatePost(context.Background(), &auth.Principal{ID: 42, Username: "testuser"}, domain.NewPostInput{Title: "title", Content: "content"})

	assert.Nil(t, post)
	assert.ErrorIs(t, err, problem.ErrFeatureDisabled)
}

func TestPostQueryUseCase_GetPostByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostQueryRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	svc := NewPostQueryUseCase(mockRepo, mockLikeRepo, mockLog)

	ctx := context.Background()
	username := "testuser"
	postID := 1

	t.Run("success", func(t *testing.T) {
		expectedPost := &domain.Post{ID: postID, Username: username, Title: "Test Title"}
		mockRepo.EXPECT().GetByID(ctx, postID).Return(expectedPost, nil)

		post, err := svc.GetPostByID(ctx, postID)

		assert.NoError(t, err)
		assert.Equal(t, expectedPost, post)
	})

	t.Run("not found", func(t *testing.T) {
		mockRepo.EXPECT().GetByID(ctx, postID).Return(nil, domain.ErrPostNotFound)

		post, err := svc.GetPostByID(ctx, postID)

		assert.Error(t, err)
		assert.Nil(t, post)
		assert.True(t, errors.Is(err, domain.ErrPostNotFound))
	})

	t.Run("repository error", func(t *testing.T) {
		mockRepo.EXPECT().GetByID(ctx, postID).Return(nil, errors.New("db error"))
		mockLog.EXPECT().Error(ctx, "failed to get post by id", "postID", postID, "error", gomock.Any())

		post, err := svc.GetPostByID(ctx, postID)

		assert.Error(t, err)
		assert.Nil(t, post)
		assert.True(t, errors.Is(err, problem.ErrRepositoryFailure))
	})

	t.Run("invalid id", func(t *testing.T) {
		post, err := svc.GetPostByID(ctx, 0)

		assert.Error(t, err)
		assert.Nil(t, post)
		assert.True(t, errors.Is(err, domain.ErrInvalidPost))
	})
}

func TestPostQueryUseCase_GetPosts(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostQueryRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	svc := NewPostQueryUseCase(mockRepo, mockLikeRepo, mockLog)

	ctx := context.Background()
	username := "testuser"
	userID := 1
	limit := 10

	t.Run("success", func(t *testing.T) {
		expectedPosts := []*domain.Post{
			{ID: 1, Username: username, Title: "Post 1"},
			{ID: 2, Username: username, Title: "Post 2"},
		}
		mockRepo.EXPECT().GetUserPosts(ctx, userID, nil, limit+1).Return(expectedPosts, nil)

		posts, nextCursor, hasMore, err := svc.GetPosts(ctx, userID, nil, limit)

		assert.NoError(t, err)
		assert.Equal(t, expectedPosts, posts)
		assert.Nil(t, nextCursor)
		assert.False(t, hasMore)
	})

	t.Run("empty results", func(t *testing.T) {
		mockRepo.EXPECT().GetUserPosts(ctx, userID, nil, limit+1).Return([]*domain.Post{}, nil)

		posts, _, _, err := svc.GetPosts(ctx, userID, nil, limit)

		assert.NoError(t, err)
		assert.Empty(t, posts)
	})

	t.Run("repository error", func(t *testing.T) {
		mockRepo.EXPECT().GetUserPosts(ctx, userID, nil, limit+1).Return(nil, errors.New("db error"))
		mockLog.EXPECT().Error(ctx, "failed to get posts for user", "userID", userID, "error", gomock.Any())

		posts, _, _, err := svc.GetPosts(ctx, userID, nil, limit)

		assert.Error(t, err)
		assert.Nil(t, posts)
		assert.True(t, errors.Is(err, problem.ErrRepositoryFailure))
	})

	t.Run("pagination defaults", func(t *testing.T) {
		mockRepo.EXPECT().GetUserPosts(ctx, userID, nil, 11).Return([]*domain.Post{}, nil)

		_, _, _, err := svc.GetPosts(ctx, userID, nil, 0)

		assert.NoError(t, err)
	})
}

func TestPostCommandUseCase_UpdatePost(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostCommandRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockUserRepo := mocks.NewMockUserLookup(ctrl)
	mockPublisher := mocks.NewMockPublisher(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	mockEvaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	svc := NewPostCommandUseCase(mockRepo, mockLikeRepo, mockUserRepo, mockPublisher, mockLog, mockEvaluator, noopMediaMetrics{})

	ctx := context.Background()
	username := "testuser"
	userID := 1
	postID := 1
	initialTitle := "Old Title"
	initialContent := "Old Content"

	t.Run("success full update", func(t *testing.T) {
		existingPost := &domain.Post{ID: postID, UserID: userID, Username: username, Title: initialTitle, Content: initialContent}
		newTitle := "New Title"
		newContent := "New Content"

		mockRepo.EXPECT().Load(ctx, postID).Return(existingPost, nil)
		mockRepo.EXPECT().Save(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, post *domain.Post) error {
			assert.Equal(t, newTitle, post.Title)
			assert.Equal(t, newContent, post.Content)
			return nil
		})
		mockLog.EXPECT().Info(ctx, "post updated successfully", "postID", postID, "userID", userID)

		post, err := svc.UpdatePost(ctx, &auth.Principal{ID: userID}, postID, domain.PostUpdateInput{Title: newTitle, Content: newContent})

		assert.NoError(t, err)
		assert.Equal(t, newTitle, post.Title)
		assert.Equal(t, newContent, post.Content)
	})

	t.Run("success partial update - title only", func(t *testing.T) {
		existingPost := &domain.Post{ID: postID, UserID: userID, Username: username, Title: initialTitle, Content: initialContent}
		newTitle := "New Title"

		mockRepo.EXPECT().Load(ctx, postID).Return(existingPost, nil)
		mockRepo.EXPECT().Save(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, post *domain.Post) error {
			assert.Equal(t, newTitle, post.Title)
			assert.Equal(t, initialContent, post.Content)
			return nil
		})
		mockLog.EXPECT().Info(ctx, "post updated successfully", "postID", postID, "userID", userID)

		post, err := svc.UpdatePost(ctx, &auth.Principal{ID: userID}, postID, domain.PostUpdateInput{Title: newTitle, Content: ""})

		assert.NoError(t, err)
		assert.Equal(t, newTitle, post.Title)
		assert.Equal(t, initialContent, post.Content)
	})

	t.Run("success partial update - content only", func(t *testing.T) {
		existingPost := &domain.Post{ID: postID, UserID: userID, Username: username, Title: initialTitle, Content: initialContent}
		newContent := "New Content"

		mockRepo.EXPECT().Load(ctx, postID).Return(existingPost, nil)
		mockRepo.EXPECT().Save(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, post *domain.Post) error {
			assert.Equal(t, initialTitle, post.Title)
			assert.Equal(t, newContent, post.Content)
			return nil
		})
		mockLog.EXPECT().Info(ctx, "post updated successfully", "postID", postID, "userID", userID)

		post, err := svc.UpdatePost(ctx, &auth.Principal{ID: userID}, postID, domain.PostUpdateInput{Title: "", Content: newContent})

		assert.NoError(t, err)
		assert.Equal(t, initialTitle, post.Title)
		assert.Equal(t, newContent, post.Content)
	})

	t.Run("not found", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(nil, domain.ErrPostNotFound)

		post, err := svc.UpdatePost(ctx, &auth.Principal{ID: userID}, postID, domain.PostUpdateInput{Title: "New Title", Content: "New Content"})

		assert.Error(t, err)
		assert.Nil(t, post)
		assert.True(t, errors.Is(err, domain.ErrPostNotFound))
	})

	t.Run("invalid id", func(t *testing.T) {
		post, err := svc.UpdatePost(ctx, &auth.Principal{ID: userID}, 0, domain.PostUpdateInput{Title: "New Title", Content: "New Content"})

		assert.Error(t, err)
		assert.Nil(t, post)
		assert.True(t, errors.Is(err, domain.ErrInvalidPost))
	})
}

func TestPostCommandUseCase_DeletePost(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostCommandRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockUserRepo := mocks.NewMockUserLookup(ctrl)
	mockPublisher := mocks.NewMockPublisher(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	mockEvaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	svc := NewPostCommandUseCase(mockRepo, mockLikeRepo, mockUserRepo, mockPublisher, mockLog, mockEvaluator, noopMediaMetrics{})

	ctx := context.Background()
	username := "testuser"
	userID := 1
	postID := 1

	t.Run("success", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID, UserID: userID, Username: username}, nil)
		mockRepo.EXPECT().Delete(ctx, gomock.Any()).Return(nil)
		mockLog.EXPECT().Info(ctx, "post deleted successfully", "postID", postID, "userID", userID)

		err := svc.DeletePost(ctx, userID, postID)

		assert.NoError(t, err)
	})

	t.Run("repository error on delete", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID, UserID: userID, Username: username}, nil)
		mockRepo.EXPECT().Delete(ctx, gomock.Any()).Return(errors.New("db error"))
		mockLog.EXPECT().Error(ctx, "failed to delete post", "postID", postID, "error", gomock.Any())

		err := svc.DeletePost(ctx, userID, postID)

		assert.Error(t, err)
		assert.True(t, errors.Is(err, problem.ErrRepositoryFailure))
	})

	t.Run("invalid id", func(t *testing.T) {
		err := svc.DeletePost(ctx, userID, 0)

		assert.Error(t, err)
		assert.True(t, errors.Is(err, domain.ErrInvalidPost))
	})
}

func TestPostCommandUseCase_LikePost(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostCommandRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockUserRepo := mocks.NewMockUserLookup(ctrl)
	mockPublisher := mocks.NewMockPublisher(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	mockEvaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	svc := NewPostCommandUseCase(mockRepo, mockLikeRepo, mockUserRepo, mockPublisher, mockLog, mockEvaluator, noopMediaMetrics{})

	ctx := context.Background()
	username := "testuser"
	actor := &auth.Principal{ID: 1, Username: username}
	postID := 1

	t.Run("success - new like", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID, UserID: 2, Username: "postowner", LikeCount: 4}, nil)
		mockLikeRepo.EXPECT().SetLiked(ctx, postID, actor.ID, true).Return(5, true, nil)
		mockUserRepo.EXPECT().GetUserByID(ctx, 2).Return(&domain.Author{ID: 2, Username: "postowner"}, nil)
		mockPublisher.EXPECT().Publish(ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, event pkgports.Event) error {
			assert.Equal(t, "user:2", event.Key)
			return nil
		})
		mockLog.EXPECT().Info(ctx, "post liked successfully", "postID", postID, "userID", actor.ID)

		count, err := svc.LikePost(ctx, postID, actor)
		assert.NoError(t, err)
		assert.Equal(t, 5, count)
	})

	t.Run("success idempotent - already liked", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID, LikeCount: 4}, nil)
		mockLikeRepo.EXPECT().SetLiked(ctx, postID, actor.ID, true).Return(4, false, nil)

		count, err := svc.LikePost(ctx, postID, actor)
		assert.NoError(t, err)
		assert.Equal(t, 4, count)
	})

	t.Run("post not found", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(nil, domain.ErrPostNotFound)

		count, err := svc.LikePost(ctx, postID, actor)
		assert.Error(t, err)
		assert.True(t, errors.Is(err, domain.ErrPostNotFound))
		assert.Equal(t, 0, count)
	})

	t.Run("invalid input", func(t *testing.T) {
		_, err := svc.LikePost(ctx, 0, actor)
		assert.ErrorIs(t, err, domain.ErrInvalidPostID)
		_, err = svc.LikePost(ctx, postID, nil)
		assert.ErrorIs(t, err, problem.ErrInvalidUsername)
	})

	t.Run("write failures", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID}, nil)
		mockLikeRepo.EXPECT().SetLiked(ctx, postID, actor.ID, true).Return(0, false, errors.New("write failed"))
		mockLog.EXPECT().Error(ctx, "failed to set like state", "postID", postID, "userID", actor.ID, "error", gomock.Any())
		_, err := svc.LikePost(ctx, postID, actor)
		assert.Error(t, err)
	})
}

func TestPostCommandUseCase_UnlikePost(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := mocks.NewMockPostCommandRepository(ctrl)
	mockLikeRepo := mocks.NewMockLikeRepository(ctrl)
	mockUserRepo := mocks.NewMockUserLookup(ctrl)
	mockPublisher := mocks.NewMockPublisher(ctrl)
	mockLog := mocks.NewMockLogger(ctrl)
	mockEvaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	svc := NewPostCommandUseCase(mockRepo, mockLikeRepo, mockUserRepo, mockPublisher, mockLog, mockEvaluator, noopMediaMetrics{})

	ctx := context.Background()
	username := "testuser"
	actor := &auth.Principal{ID: 1, Username: username}
	postID := 1

	t.Run("success - unlike existing", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID, LikeCount: 4}, nil)
		mockLikeRepo.EXPECT().SetLiked(ctx, postID, actor.ID, false).Return(3, true, nil)
		mockLog.EXPECT().Info(ctx, "post unliked successfully", "postID", postID, "userID", actor.ID)

		count, err := svc.UnlikePost(ctx, postID, actor)
		assert.NoError(t, err)
		assert.Equal(t, 3, count)
	})

	t.Run("success idempotent - not liked", func(t *testing.T) {
		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID, LikeCount: 4}, nil)
		mockLikeRepo.EXPECT().SetLiked(ctx, postID, actor.ID, false).Return(4, false, nil)

		count, err := svc.UnlikePost(ctx, postID, actor)
		assert.NoError(t, err)
		assert.Equal(t, 4, count)
	})

	t.Run("invalid input and failures", func(t *testing.T) {
		_, err := svc.UnlikePost(ctx, 0, actor)
		assert.ErrorIs(t, err, domain.ErrInvalidPost)
		_, err = svc.UnlikePost(ctx, postID, nil)
		assert.ErrorIs(t, err, problem.ErrInvalidUsername)

		mockRepo.EXPECT().Load(ctx, postID).Return(nil, domain.ErrPostNotFound)
		_, err = svc.UnlikePost(ctx, postID, actor)
		assert.ErrorIs(t, err, domain.ErrPostNotFound)

		mockRepo.EXPECT().Load(ctx, postID).Return(&domain.Post{ID: postID}, nil)
		mockLikeRepo.EXPECT().SetLiked(ctx, postID, actor.ID, false).Return(0, false, errors.New("delete failed"))
		mockLog.EXPECT().Error(ctx, "failed to set like state", "postID", postID, "userID", actor.ID, "error", gomock.Any())
		_, err = svc.UnlikePost(ctx, postID, actor)
		assert.Error(t, err)
	})
}

func TestPostCommandUseCase_PublishLikeNotificationFailures(t *testing.T) {
	ctrl := gomock.NewController(t)
	posts := mocks.NewMockPostCommandRepository(ctrl)
	likes := mocks.NewMockLikeRepository(ctrl)
	users := mocks.NewMockUserLookup(ctrl)
	publisher := mocks.NewMockPublisher(ctrl)
	log := mocks.NewMockLogger(ctrl)
	evaluator := mocks.NewMockFeatureFlagEvaluator(ctrl)
	uc := NewPostCommandUseCase(posts, likes, users, publisher, log, evaluator, noopMediaMetrics{}).(*postCommandUseCase)
	ctx := context.Background()
	post := &domain.Post{ID: 1, UserID: 1, Username: "owner"}
	actor := &auth.Principal{ID: 2, Username: "liker"}

	users.EXPECT().GetUserByID(ctx, 1).Return(nil, errors.New("lookup failed"))
	log.EXPECT().Error(ctx, "failed to resolve post owner for like notification", "userID", 1, "error", gomock.Any())
	assert.NoError(t, uc.publishLikeNotification(ctx, post, actor))

	users.EXPECT().GetUserByID(ctx, 1).Return(nil, nil)
	assert.NoError(t, uc.publishLikeNotification(ctx, post, actor))

	users.EXPECT().GetUserByID(ctx, 1).Return(&domain.Author{ID: 1, Username: "owner"}, nil)
	publisher.EXPECT().Publish(ctx, gomock.Any()).Return(errors.New("publish failed"))
	log.EXPECT().Error(ctx, "failed to publish like notification", "error", gomock.Any())
	assert.Error(t, uc.publishLikeNotification(ctx, post, actor))
}

// noopMediaMetrics satisfies ports.MediaMetrics for tests that do not assert metrics.
type noopMediaMetrics struct{}

func (noopMediaMetrics) ObserveUpload(domain.UploadResult, domain.UploadReason) {}
func (noopMediaMetrics) ObserveAttachRejection(domain.AttachRejectionReason)    {}
func (noopMediaMetrics) ObserveStorageFailure(domain.StorageOperation)          {}
func (noopMediaMetrics) ObserveCleanup(domain.CleanupKind, int)                 {}
func (noopMediaMetrics) ObserveProcessingDuration(float64)                      {}

type createFixture struct {
	repo      *mocks.MockPostCommandRepository
	publisher *mocks.MockPublisher
	log       *mocks.MockLogger
	evaluator *mocks.MockFeatureFlagEvaluator
	metrics   *mocks.MockMediaMetrics
	svc       *postCommandUseCase
}

func newCreateFixture(t *testing.T) *createFixture {
	ctrl := gomock.NewController(t)
	f := &createFixture{
		repo:      mocks.NewMockPostCommandRepository(ctrl),
		publisher: mocks.NewMockPublisher(ctrl),
		log:       mocks.NewMockLogger(ctrl),
		evaluator: mocks.NewMockFeatureFlagEvaluator(ctrl),
		metrics:   mocks.NewMockMediaMetrics(ctrl),
	}
	f.svc = NewPostCommandUseCase(f.repo, mocks.NewMockLikeRepository(ctrl), mocks.NewMockUserLookup(ctrl), f.publisher, f.log, f.evaluator, f.metrics).(*postCommandUseCase)
	return f
}

func flag(enabled bool) featureflagdomain.FeatureFlagDecision {
	if !enabled {
		return featureflagdomain.FeatureFlagDecision{Enabled: false, Source: featureflagdomain.SourceDisabledAll}
	}
	return featureflagdomain.FeatureFlagDecision{Enabled: true, Source: featureflagdomain.SourceEnabledAll}
}

var author = &auth.Principal{ID: 42, Username: "testuser"}

func TestCreatePost_ImageOnlySucceeds(t *testing.T) {
	f := newCreateFixture(t)
	ctx := context.Background()
	f.evaluator.EXPECT().Evaluate(ctx, "post-creation", "testuser").Return(flag(true))
	f.evaluator.EXPECT().Evaluate(ctx, "post-images", "testuser").Return(flag(true))
	f.repo.EXPECT().Save(ctx, gomock.Any()).DoAndReturn(func(_ context.Context, post *domain.Post) error {
		require.Len(t, post.PendingAttachments(), 2)
		assert.Equal(t, "u1", post.Images[0].ID)
		assert.Equal(t, "Boats", post.Images[0].AltText)
		assert.Equal(t, 2, post.Images[1].Position)
		post.ID = 9
		return nil
	})
	f.log.EXPECT().Info(ctx, "post created successfully", "postID", 9, "username", "testuser")

	post, err := f.svc.CreatePost(ctx, author, domain.NewPostInput{Title: "Harbour", Images: []domain.ImageSlot{{UploadID: "u1", AltText: " Boats "}, {UploadID: "u2"}}})
	require.NoError(t, err)
	assert.Equal(t, 9, post.ID)
}

func TestCreatePost_TextOnlyNeverEvaluatesImageFlag(t *testing.T) {
	f := newCreateFixture(t)
	ctx := context.Background()
	f.evaluator.EXPECT().Evaluate(ctx, "post-creation", "testuser").Return(flag(true))
	// No "post-images" expectation: evaluating it would fail the test.
	f.repo.EXPECT().Save(ctx, gomock.Any()).Return(nil)
	f.log.EXPECT().Info(ctx, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())

	_, err := f.svc.CreatePost(ctx, author, domain.NewPostInput{Title: "t", Content: "plain text body"})
	assert.NoError(t, err)
}

func TestCreatePost_ImageFlagOffRejectsImagesButNotText(t *testing.T) {
	f := newCreateFixture(t)
	ctx := context.Background()
	f.evaluator.EXPECT().Evaluate(ctx, "post-creation", "testuser").Return(flag(true)).Times(2)
	f.evaluator.EXPECT().Evaluate(ctx, "post-images", "testuser").Return(featureflagdomain.FeatureFlagDecision{Source: featureflagdomain.SourceUnknown})
	f.metrics.EXPECT().ObserveAttachRejection(domain.AttachFeatureDisabled)

	_, err := f.svc.CreatePost(ctx, author, domain.NewPostInput{Title: "t", Images: []domain.ImageSlot{{UploadID: "u1"}}})
	assert.ErrorIs(t, err, domain.ErrPostImagesDisabled)

	f.repo.EXPECT().Save(ctx, gomock.Any()).Return(nil)
	f.log.EXPECT().Info(ctx, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
	_, err = f.svc.CreatePost(ctx, author, domain.NewPostInput{Title: "t", Content: "still allowed"})
	assert.NoError(t, err)
}

func TestCreatePost_AttachFailureRollsBack(t *testing.T) {
	f := newCreateFixture(t)
	ctx := context.Background()
	f.evaluator.EXPECT().Evaluate(ctx, "post-creation", "testuser").Return(flag(true))
	f.evaluator.EXPECT().Evaluate(ctx, "post-images", "testuser").Return(flag(true))
	// Save runs inside InTransaction; the repository reports a foreign/expired upload.
	f.repo.EXPECT().Save(ctx, gomock.Any()).Return(domain.ErrImageUploadUnavailable)
	f.metrics.EXPECT().ObserveAttachRejection(domain.AttachUploadUnavailable)

	post, err := f.svc.CreatePost(ctx, author, domain.NewPostInput{Title: "t", Images: []domain.ImageSlot{{UploadID: "someone-elses"}}})
	assert.Nil(t, post)
	assert.ErrorIs(t, err, domain.ErrImageUploadUnavailable)
	assert.NotErrorIs(t, err, problem.ErrRepositoryFailure)
}

func TestCreatePost_RunsSaveInTransaction(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := newCreateFixture(t)
	tx := &recordingTransactions{Publisher: mocks.NewMockPublisher(ctrl)}
	f.svc.publisher = tx
	ctx := context.Background()
	f.evaluator.EXPECT().Evaluate(ctx, "post-creation", "testuser").Return(flag(true))
	f.repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(txCtx context.Context, _ *domain.Post) error {
		assert.True(t, tx.inside, "Save must run inside the transaction")
		return nil
	})
	f.log.EXPECT().Info(ctx, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
	_, err := f.svc.CreatePost(ctx, author, domain.NewPostInput{Title: "t", Content: "body text"})
	require.NoError(t, err)
	assert.Equal(t, 1, tx.calls)
}

func TestCreatePost_InvalidImageListsAreCounted(t *testing.T) {
	cases := map[string]struct {
		input  domain.NewPostInput
		want   error
		reason domain.AttachRejectionReason
	}{
		"no text and no image": {domain.NewPostInput{Title: "t", Content: "  "}, domain.ErrPostContentRequired, domain.AttachContentRequired},
		"five images":          {domain.NewPostInput{Title: "t", Images: []domain.ImageSlot{{UploadID: "1"}, {UploadID: "2"}, {UploadID: "3"}, {UploadID: "4"}, {UploadID: "5"}}}, domain.ErrTooManyImages, domain.AttachTooManyImages},
		"duplicate upload":     {domain.NewPostInput{Title: "t", Images: []domain.ImageSlot{{UploadID: "1"}, {UploadID: "1"}}}, domain.ErrDuplicateImage, domain.AttachDuplicate},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newCreateFixture(t)
			f.evaluator.EXPECT().Evaluate(gomock.Any(), "post-creation", "testuser").Return(flag(true))
			f.metrics.EXPECT().ObserveAttachRejection(tc.reason)
			_, err := f.svc.CreatePost(context.Background(), author, tc.input)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

// recordingTransactions is a TransactionalPublisher that records whether
// work runs inside InTransaction.
type recordingTransactions struct {
	pkgports.Publisher
	inside bool
	calls  int
}

func (r *recordingTransactions) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	r.calls++
	r.inside = true
	defer func() { r.inside = false }()
	return fn(ctx)
}

func persisted(ids ...string) *domain.Post {
	post := &domain.Post{ID: 5, UserID: 42, Username: "testuser", Title: "t", Content: "existing body"}
	images := make([]domain.PostImage, 0, len(ids))
	for i, id := range ids {
		images = append(images, domain.PostImage{ID: id, PostID: 5, Position: i + 1})
	}
	post.RestoreImages(images)
	return post
}

func slots(s ...domain.ImageSlot) *[]domain.ImageSlot { return &s }

func TestUpdatePost_NilImagesLeavesImagesUnchanged(t *testing.T) {
	f := newCreateFixture(t)
	ctx := context.Background()
	f.repo.EXPECT().Load(ctx, 5).Return(persisted("a", "b"), nil)
	f.repo.EXPECT().Save(ctx, gomock.Any()).DoAndReturn(func(_ context.Context, post *domain.Post) error {
		assert.Equal(t, []string{"a", "b"}, []string{post.Images[0].ID, post.Images[1].ID})
		assert.Empty(t, post.RemovedImageIDs())
		assert.Empty(t, post.PendingAttachments())
		return nil
	})
	f.log.EXPECT().Info(ctx, "post updated successfully", "postID", 5, "userID", 42)

	_, err := f.svc.UpdatePost(ctx, author, 5, domain.PostUpdateInput{Title: "renamed"})
	require.NoError(t, err)
}

func TestUpdatePost_AppliesFullDiff(t *testing.T) {
	f := newCreateFixture(t)
	ctx := context.Background()
	f.repo.EXPECT().Load(ctx, 5).Return(persisted("a", "b", "c"), nil)
	f.evaluator.EXPECT().Evaluate(ctx, "post-images", "testuser").Return(flag(true))
	f.repo.EXPECT().Save(ctx, gomock.Any()).DoAndReturn(func(_ context.Context, post *domain.Post) error {
		order := make([]string, 0, len(post.Images))
		for _, image := range post.Images {
			order = append(order, image.ID)
		}
		assert.Equal(t, []string{"new", "c", "a"}, order)
		assert.Equal(t, "described", post.Images[2].AltText)
		assert.Equal(t, []string{"b"}, post.RemovedImageIDs())
		require.Len(t, post.PendingAttachments(), 1)
		return nil
	})
	f.log.EXPECT().Info(ctx, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())

	_, err := f.svc.UpdatePost(ctx, author, 5, domain.PostUpdateInput{Images: slots(
		domain.ImageSlot{UploadID: "new"}, domain.ImageSlot{ExistingID: "c"}, domain.ImageSlot{ExistingID: "a", AltText: "described"},
	)})
	require.NoError(t, err)
}

func TestUpdatePost_FlagOffAllowsRemovingAndReorderingOnly(t *testing.T) {
	t.Run("remove and reorder never consult the flag", func(t *testing.T) {
		f := newCreateFixture(t)
		ctx := context.Background()
		f.repo.EXPECT().Load(ctx, 5).Return(persisted("a", "b", "c"), nil)
		f.repo.EXPECT().Save(ctx, gomock.Any()).Return(nil)
		f.log.EXPECT().Info(ctx, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
		_, err := f.svc.UpdatePost(ctx, author, 5, domain.PostUpdateInput{Images: slots(domain.ImageSlot{ExistingID: "c"}, domain.ImageSlot{ExistingID: "a"})})
		require.NoError(t, err)
	})
	t.Run("adding an upload is refused", func(t *testing.T) {
		f := newCreateFixture(t)
		ctx := context.Background()
		f.repo.EXPECT().Load(ctx, 5).Return(persisted("a"), nil)
		f.evaluator.EXPECT().Evaluate(ctx, "post-images", "testuser").Return(flag(false))
		f.metrics.EXPECT().ObserveAttachRejection(domain.AttachFeatureDisabled)
		_, err := f.svc.UpdatePost(ctx, author, 5, domain.PostUpdateInput{Images: slots(domain.ImageSlot{ExistingID: "a"}, domain.ImageSlot{UploadID: "new"})})
		assert.ErrorIs(t, err, domain.ErrPostImagesDisabled)
	})
}

func TestUpdatePost_Refusals(t *testing.T) {
	t.Run("removing the last image of an image-only post", func(t *testing.T) {
		f := newCreateFixture(t)
		post := persisted("a")
		post.Content = ""
		f.repo.EXPECT().Load(gomock.Any(), 5).Return(post, nil)
		f.metrics.EXPECT().ObserveAttachRejection(domain.AttachContentRequired)
		_, err := f.svc.UpdatePost(context.Background(), author, 5, domain.PostUpdateInput{Images: slots()})
		assert.ErrorIs(t, err, domain.ErrPostContentRequired)
	})
	t.Run("a non-owner", func(t *testing.T) {
		f := newCreateFixture(t)
		f.repo.EXPECT().Load(gomock.Any(), 5).Return(persisted("a"), nil)
		_, err := f.svc.UpdatePost(context.Background(), &auth.Principal{ID: 99, Username: "intruder"}, 5, domain.PostUpdateInput{Images: slots()})
		assert.ErrorIs(t, err, domain.ErrPostNotOwned)
	})
	t.Run("an id that is not on this post", func(t *testing.T) {
		f := newCreateFixture(t)
		f.repo.EXPECT().Load(gomock.Any(), 5).Return(persisted("a"), nil)
		f.metrics.EXPECT().ObserveAttachRejection(domain.AttachUploadUnavailable)
		_, err := f.svc.UpdatePost(context.Background(), author, 5, domain.PostUpdateInput{Images: slots(domain.ImageSlot{ExistingID: "someone-elses-image"})})
		assert.ErrorIs(t, err, domain.ErrImageUploadUnavailable)
	})
}

func TestUpdatePost_RunsInsideOneTransaction(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := newCreateFixture(t)
	tx := &recordingTransactions{Publisher: mocks.NewMockPublisher(ctrl)}
	f.svc.publisher = tx
	f.repo.EXPECT().Load(gomock.Any(), 5).DoAndReturn(func(context.Context, int) (*domain.Post, error) {
		assert.True(t, tx.inside, "Load must run inside the transaction to take the row lock")
		return persisted("a"), nil
	})
	f.repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(context.Context, *domain.Post) error {
		assert.True(t, tx.inside, "Save must run inside the same transaction")
		return nil
	})
	f.log.EXPECT().Info(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
	_, err := f.svc.UpdatePost(context.Background(), author, 5, domain.PostUpdateInput{Images: slots(domain.ImageSlot{ExistingID: "a"})})
	require.NoError(t, err)
	assert.Equal(t, 1, tx.calls)
}

func TestDeletePost_RunsInOneTransactionAndChecksOwner(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := newCreateFixture(t)
	tx := &recordingTransactions{Publisher: mocks.NewMockPublisher(ctrl)}
	f.svc.publisher = tx
	f.repo.EXPECT().Load(gomock.Any(), 5).DoAndReturn(func(context.Context, int) (*domain.Post, error) {
		assert.True(t, tx.inside)
		return persisted("a", "b"), nil
	})
	f.repo.EXPECT().Delete(gomock.Any(), gomock.Any()).DoAndReturn(func(context.Context, *domain.Post) error {
		assert.True(t, tx.inside, "post and image removal must commit together")
		return nil
	})
	f.log.EXPECT().Info(gomock.Any(), "post deleted successfully", "postID", 5, "userID", 42)
	require.NoError(t, f.svc.DeletePost(context.Background(), 42, 5))

	f.repo.EXPECT().Load(gomock.Any(), 5).Return(persisted("a"), nil)
	assert.ErrorIs(t, f.svc.DeletePost(context.Background(), 99, 5), domain.ErrPostNotOwned)
}
