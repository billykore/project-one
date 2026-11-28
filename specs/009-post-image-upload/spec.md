# Feature Specification: Post Image Attachments

**Feature Branch**: `009-post-image-upload`

**Created**: 2026-11-27

**Status**: Draft

**Input**: User description: "Allow authors to attach images to their posts. Authors can attach up to 4 images when creating a post and can add, remove, or reorder images when editing their own post. Each image accepts optional alt text (up to 300 characters) so screen-reader users can understand it. Accepted formats are JPEG, PNG, and WebP, up to 5 MB per image; anything else is rejected with a clear, specific message before the post is saved, and the author's typed content is not lost. A post may contain only images, only text, or both. Readers see a post's images in the feed, on the post detail page, and in a user's post list. Images show in the author's chosen order, keep their aspect ratio, and load without slowing down the rest of the page; a reader can open an image at full size. If an image cannot be displayed, the post still renders with its text and alt text. Only the post's author can change its images. Deleting a post or removing an image makes that image unavailable to everyone, and uploaded images that are never attached to a saved post are eventually removed. Location and camera metadata embedded in uploaded photos must never be visible to other users. The capability is controlled by a feature flag so it can be enabled per environment and rolled out gradually; when the flag is off, existing image posts still display but new images cannot be added. Operators can observe upload volume, rejections, and storage failures without exposing user identities or file names. Existing text-only posts, their API responses, and the feed must keep working unchanged. Out of scope: video, GIF animation, image editing or filters, profile avatars, and automated content moderation."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Publish a Post with Images (Priority: P1)

As a signed-in author, I can attach up to four images to a new post, give each one optional alt text, arrange them in the order I want, and publish, so that I can share visual content alongside — or instead of — written text.

**Why this priority**: Attaching images at creation time is the core value of the feature. Without it, nothing else (display, editing, rollout) has anything to act on.

**Independent Test**: With the capability enabled, create a post with a title, no body text, and three images with alt text in a chosen order; confirm the post is saved and that the author's view of it shows the three images in the chosen order with their alt text.

**Acceptance Scenarios**:

1. **Given** the capability is enabled for an author, **When** they create a post with a title, body text, and between one and four valid images, **Then** the post is saved with those images in the order the author arranged them.
2. **Given** the capability is enabled, **When** an author creates a post with a title and at least one image but no body text, **Then** the post is saved as an image-only post.
3. **Given** an author enters alt text of up to 300 characters for an image, **When** the post is saved, **Then** that alt text is stored with the image and presented to assistive technology wherever the image appears.
4. **Given** an author has already selected four images, **When** they try to add a fifth, **Then** the addition is refused with a message stating that a post can have at most four images, and the four existing selections, title, body, and alt text remain intact.
5. **Given** an author selects a file that is not JPEG, PNG, or WebP, is larger than 5 MB, is animated, or is damaged, **When** the file is checked, **Then** that file alone is rejected with a message naming the file's specific problem and the accepted formats and size limit, and the author's title, body, other images, and alt text are kept.
6. **Given** an author enters alt text longer than 300 characters, **When** they try to save, **Then** saving is refused with a message identifying the affected image and the 300-character limit, and nothing the author entered is lost.
7. **Given** an author uploads a photo containing location or camera metadata, **When** any user (including the author) later retrieves the published image, **Then** the retrieved image contains no location, camera, device, or other embedded descriptive metadata, and it appears in its correct upright orientation.

---

### User Story 2 - View Images While Reading (Priority: P1)

As a reader, I see a post's images wherever I see the post — in my feed, on the post detail page, and in a user's post list — in the author's order and with their natural proportions, and I can open any image at full size, so that I get the full content of the post without the page becoming slow or broken.

**Why this priority**: Images that cannot be seen deliver no value. Reading surfaces have equal priority with creation; together they form the minimum viable slice.

**Independent Test**: Load the feed, a post detail page, and the author's post list containing a mix of text-only and image posts; confirm each image post shows its images in order with correct proportions, text-only posts appear exactly as before, images below the visible area do not delay the visible content, and any image can be opened at full size and closed again with mouse or keyboard.

**Acceptance Scenarios**:

1. **Given** a post has images, **When** a reader views it in the feed, on its detail page, or in the author's post list, **Then** the images appear in the author's chosen order without being stretched, squashed, or cropped in a way that hides the image's proportions.
2. **Given** a reader is looking at a post's image, **When** they activate it by pointer or keyboard, **Then** the image opens at full size in a viewer that can be closed by pointer or keyboard and that returns focus to where the reader was.
3. **Given** a page contains many image posts, **When** a reader opens it, **Then** the text and controls in view are usable without waiting for images, images outside the visible area are not fetched until the reader approaches them, and the page layout does not jump as images arrive.
4. **Given** an image cannot be retrieved or displayed, **When** the post is shown, **Then** the post still renders with its title, body, and other images, and the failed image's place shows its alt text (or a neutral "image unavailable" indication when it has no alt text).
5. **Given** a reader uses a screen reader, **When** they reach a post's images, **Then** each image is announced with its alt text, and images with no alt text are announced in a way that identifies them as images of the post (such as their position, "image 2 of 3") rather than by a file name.
6. **Given** a post has no images, **When** it is shown anywhere, **Then** it looks and behaves exactly as text-only posts did before this feature.

---

### User Story 3 - Edit a Post's Images (Priority: P2)

As the author of a post, I can add images, remove images, reorder them, and change their alt text when editing my post, so that I can correct mistakes or improve the post after publishing.

**Why this priority**: Editing is important for correction and accessibility improvements, but a post with images is already useful without it.

**Independent Test**: Edit an existing post with three images: remove the second, add one new image, move the new image to the first position, change one alt text, and save; confirm readers then see exactly the new set in the new order with the new alt text, and that the removed image can no longer be retrieved.

**Acceptance Scenarios**:

1. **Given** an author is editing their own post, **When** they add, remove, or reorder images or change alt text and save, **Then** readers see the updated set, order, and alt text, and the total never exceeds four images.
2. **Given** an author removes an image from their post and saves, **When** anyone (including someone holding the image's former address) tries to retrieve it, **Then** it is no longer available within 60 seconds of the save.
3. **Given** a post's body is empty, **When** the author tries to remove its last image without adding body text, **Then** saving is refused with a message explaining that a post needs body text or at least one image, and the edit form keeps the author's changes.
4. **Given** a signed-in user who is not the author, **When** they attempt to add, remove, reorder, or re-describe any image of that post by any means, **Then** the attempt is refused and the post's images are unchanged.
5. **Given** an author abandons an edit without saving, **When** the post is viewed, **Then** its images, order, and alt text are exactly as they were before the edit began.

---

### User Story 4 - Delete Posts and Clean Up Unused Uploads (Priority: P2)

As an author, I can trust that deleting my post removes its images for everyone, and that images I uploaded but never published do not linger, so that content I chose not to share is not left exposed.

**Why this priority**: This is a privacy and trust guarantee rather than a primary workflow; it must hold before broad rollout but is not needed to demonstrate the core experience.

**Independent Test**: Publish a post with two images, note their addresses, delete the post, and confirm neither address works; separately, upload an image during post creation, abandon the form, and confirm the upload is removed after the retention window.

**Acceptance Scenarios**:

1. **Given** a post with images is deleted by its author, **When** anyone tries to retrieve any of its images, **Then** they are unavailable within 60 seconds of the deletion.
2. **Given** an author uploads images but never saves a post that uses them, **When** 24 hours have passed since upload, **Then** those uploads are permanently removed.
3. **Given** an image has been uploaded but not yet attached to a saved post, **When** any user other than the uploader tries to retrieve it, **Then** it is not available to them.

---

### User Story 5 - Roll Out and Observe the Capability (Priority: P3)

As an operator, I can enable image attachments per environment and gradually for a growing share of authors, and I can see how many uploads succeed, why uploads are rejected, and whether storage is failing, without seeing who uploaded what, so that I can release the capability safely and respond quickly to problems.

**Why this priority**: Controlled rollout and observability reduce release risk but deliver no direct user value; they are required before general availability rather than for the first demonstrable slice.

**Independent Test**: With the capability disabled for an author, confirm they cannot add new images but still see existing image posts; enable it for them and confirm they can; then perform accepted uploads, rejected uploads, and a simulated storage failure, and confirm the operator view shows matching counts by outcome and reason with no account identifier or file name anywhere.

**Acceptance Scenarios**:

1. **Given** the capability is disabled for an author, **When** they create or edit a post, **Then** no image-adding control is offered, any attempt to add an image by other means is refused with a message that image attachments are unavailable, and creating or editing text works as before.
2. **Given** the capability is disabled, **When** anyone views posts that already have images, **Then** those images still display normally, and the post's author can still remove images, reorder them, change their alt text, or delete the post.
3. **Given** an operator changes the capability's availability, **When** the change takes effect, **Then** authors' ability to add images follows the new setting within the feature-flag system's existing propagation time and without a deployment or restart.
4. **Given** uploads are accepted, rejected, or fail in storage, **When** an operator looks at the monitoring view, **Then** they can see upload volume, rejections grouped by reason, and storage failures grouped by operation, and no account identifier, username, file name, image address, or raw storage error appears in it.

---

### Edge Cases

- A file has a `.jpg` name but is actually another format, or has no extension at all; acceptance is decided by the file's actual content, not its name or declared type.
- A file is exactly 5 MB, or 5 MB plus one byte; exactly 5 MB is accepted and anything larger is rejected.
- An image is valid but has extremely large pixel dimensions or decodes to a very large size; images over 50 megapixels are rejected with a specific message, so a small file cannot exhaust processing resources.
- An animated WebP or animated PNG is selected; it is rejected with a message that animated images are not supported.
- A phone photo stored sideways with an orientation tag is uploaded; it displays upright after its metadata is removed.
- Several images are selected at once and one of them is invalid or fails to upload; valid images are kept, the failed one is identified individually with retry and remove options, and the post cannot be saved while any selected image is still uploading or in a failed state.
- The author's session expires or the connection drops mid-upload; the author's typed title, body, and alt text remain in the form and they can retry after signing back in or reconnecting.
- Storage is unavailable when the post is saved; the save fails as a whole with a retryable message, no post is created with a partial set of images, and the form keeps everything the author entered.
- An author tries to attach an upload that belongs to someone else, has expired, or is already attached to another post; the save is refused and no image is attached.
- The capability is turned off while an author has the compose form open with images selected; the save is refused with a message that image attachments are unavailable, and the author can remove the images and keep their text.
- A reader has a slow connection or images are blocked; posts remain readable and alt text is presented in place of each missing image.
- A post is deleted while a reader has it open; on their next interaction the images are unavailable and the page shows the post as no longer existing, as it does today.
- Alt text contains only whitespace; it is treated as no alt text. Alt text containing markup is shown as plain text, never interpreted.
- The same image file is uploaded twice to one post; both are allowed and treated as separate images.
- An author has many abandoned uploads pending; no author can hold more than 20 unattached uploads at once, and further uploads are refused with a message until earlier ones are attached or expire.

## Requirements *(mandatory)*

### Functional Requirements

**Attaching images**

- **FR-001**: Signed-in authors for whom the capability is enabled MUST be able to attach between zero and four images to a post when creating it.
- **FR-002**: The system MUST accept only still JPEG, PNG, and WebP images of at most 5 MB each and at most 50 megapixels each, determining the format from the file's actual content rather than its name or declared type.
- **FR-003**: The system MUST reject each non-conforming file individually, before the post is saved, with a message that states the specific reason (unsupported format, too large, too many pixels, animated, unreadable, too many images, too many pending uploads) and the applicable limit.
- **FR-004**: A rejected file, failed upload, or failed save MUST NOT discard the author's title, body text, other selected images, or alt text.
- **FR-005**: Authors MUST be able to give each image optional alt text of at most 300 characters; whitespace-only alt text MUST be treated as absent, and alt text MUST always be displayed as plain text.
- **FR-006**: Authors MUST be able to set the display order of a post's images before saving, using pointer, touch, or keyboard.
- **FR-007**: A post MUST have a title and MUST have either body text or at least one image. When a post has no images, the existing body-text requirements still apply unchanged.
- **FR-008**: The system MUST NOT save a post with a partial set of the images the author submitted: either every submitted image is attached in the submitted order, or the save fails and nothing changes.
- **FR-009**: An author MUST NOT be able to hold more than 20 uploaded-but-unattached images at a time.

**Privacy and access**

- **FR-010**: Before an uploaded image is made available to anyone, the system MUST remove all embedded location, camera, device, timestamp, and other descriptive metadata, after applying any orientation information so the image displays upright.
- **FR-011**: Original uploaded files, including their original metadata, MUST NOT be retrievable by any user, including the author.
- **FR-012**: Only a post's author MUST be able to add, remove, reorder, or change the alt text of that post's images; every other attempt MUST be refused without changing anything.
- **FR-013**: An uploaded image MUST be attachable only by the account that uploaded it, only while it is unattached and unexpired, and only to one post.
- **FR-014**: An unattached upload MUST NOT be retrievable by anyone other than its uploader.
- **FR-015**: Once a post is deleted or an image is removed from a post, that image MUST become unavailable to everyone, through any address previously served for it, within 60 seconds.
- **FR-016**: Uploads not attached to a saved post within 24 hours MUST be permanently removed.
- **FR-017**: Image addresses served to readers MUST NOT reveal the uploader's identity or the original file name.

**Reading**

- **FR-018**: A post's images MUST be shown wherever the post is shown: the feed, the post detail page, and a user's post list.
- **FR-019**: Images MUST be shown in the author's chosen order and keep their original aspect ratio, and the space each image needs MUST be reserved before it loads so that surrounding content does not shift.
- **FR-020**: Images outside the reader's visible area MUST be deferred until the reader approaches them, and images in list views MUST be delivered at a size appropriate for that view rather than at full resolution.
- **FR-021**: Readers MUST be able to open any image at its full available size in a viewer they can operate and close with pointer, touch, or keyboard, with focus returned to the originating image on close.
- **FR-022**: If an image cannot be retrieved or displayed, the post MUST still render its title, body, and remaining images, and show the failed image's alt text or, when there is none, a neutral "image unavailable" indication.
- **FR-023**: Each image MUST be exposed to assistive technology with its alt text; an image without alt text MUST be identified by its position within the post (for example, "image 2 of 3") and never by its file name.

**Editing and deletion**

- **FR-024**: When editing their own post, authors MUST be able to add images (up to four in total, subject to FR-027), remove images, reorder images, and change alt text in a single save.
- **FR-025**: An abandoned or failed edit MUST leave the post's images, order, and alt text exactly as they were before the edit.
- **FR-026**: Deleting a post MUST make all of its images unavailable per FR-015.

**Rollout and compatibility**

- **FR-027**: The ability to add new images MUST be controlled by a dedicated feature flag that can be set per environment and gradually rolled out to a share of signed-in authors through the existing feature-flag capability, with a safe default of disabled.
- **FR-028**: When the flag is disabled for an author, the system MUST hide image-adding controls, refuse new image uploads and new attachments with a clear message, and still let that author remove, reorder, and re-describe existing images and delete posts.
- **FR-029**: The flag MUST NOT affect the display of images already attached to posts.
- **FR-030**: Text-only posts MUST continue to be created, edited, listed, and displayed exactly as before. All existing information in post responses MUST keep its current names, meanings, and formats, and any image information MUST be purely additive so that existing consumers that ignore it keep working.

**Observability**

- **FR-031**: Operators MUST be able to observe upload volume by outcome (accepted, rejected, failed), rejections by reason category, storage failures by operation (store, retrieve, remove), and the number of expired uploads removed.
- **FR-032**: Image monitoring data and logs MUST NOT contain account identifiers, usernames, file names, image addresses, alt text, image content, or raw storage errors, and MUST use only a fixed, bounded set of categories.

### Key Entities

- **Post Image**: One still image attached to a post. It has a position within the post (1–4), optional alt text, its pixel width and height (to preserve aspect ratio), a display-ready version with descriptive metadata removed, and size-appropriate variants for list and full-size viewing. It belongs to exactly one post and stops being available when removed or when its post is deleted.
- **Image Upload**: An image that an author has uploaded but not yet attached to a saved post. It is owned by the uploading account, visible only to that account, can be attached to at most one post, and expires 24 hours after upload if never attached.
- **Post** *(existing)*: Gains an ordered list of zero to four Post Images. Its existing title, body, tags, author, timestamps, and like count are unchanged.
- **Post Images Feature Flag**: A dedicated release control, managed through the existing feature-flag capability, that decides whether a given author may add new images in the current environment.
- **Image Activity Measures**: Aggregate, identity-free counts of upload outcomes, rejection reasons, storage failures, and expired-upload removals that operators use to watch the rollout.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: An author can create a post with four images and alt text in under 2 minutes on a typical broadband connection.
- **SC-002**: 100% of files that violate a format, size, pixel, animation, or count rule are rejected before the post is saved, each with a reason-specific message, and in 100% of those cases the author's typed content remains intact.
- **SC-003**: In verification with sample photos containing location and camera data, 0 images retrieved by any user contain location, camera, or device metadata, and 100% display in the correct orientation.
- **SC-004**: On a page of 20 posts containing images, the title, body, and controls of posts in view become usable no later than 0.5 seconds after they would on an equivalent page with no images, and visible content does not shift as images finish loading.
- **SC-005**: 100% of removed images and images of deleted posts are unavailable to every user within 60 seconds, and 100% of uploads left unattached are removed within 25 hours of upload.
- **SC-006**: 100% of image-change attempts by anyone other than the post's author are refused with the post unchanged.
- **SC-007**: When an image cannot be loaded, the post's text and the image's alt text remain visible in 100% of cases.
- **SC-008**: All existing automated checks for text-only post creation, editing, listing, feed, and post responses pass without modification.
- **SC-009**: Operators can determine upload volume, rejection rate by reason, and storage failure rate for any recent hour, and an inspection of monitoring data and logs finds no account identifier, username, file name, or image address.
- **SC-010**: Enabling or disabling the capability for an environment or rollout share takes effect without a deployment, and while it is disabled, existing image posts continue to display in 100% of views.
- **SC-011**: Every image-related control (add, remove, reorder, alt text, open full size, close viewer) can be completed using only a keyboard, and every displayed image exposes either its alt text or its position to assistive technology.

## Assumptions

- **Title remains required.** Posts today require a title and body text of at least 10 characters. "Only images" means a post with a title and at least one image may omit body text; posts with no images keep today's body-text rules unchanged.
- **Who can see images.** Anyone who can currently see a post, including signed-out visitors where posts are publicly visible today, can see its images. The feature introduces no new visibility rules beyond those for unattached uploads.
- **Rollout mechanism.** The dedicated flag uses the existing feature-flag capability (per-environment availability, percentage rollout, user overrides, safe default, audit). Gradual rollout targets signed-in authors; reading is never gated.
- **Flag-off behavior for existing images.** When the flag is off, "new images cannot be added" means no uploads and no new attachments. Removing, reordering, and re-describing images already on a post remain allowed, because they add nothing new and protect authors' control over their content.
- **Retention defaults.** Unattached uploads expire after 24 hours, and the cleanup guarantee allows up to one additional hour. Each author can hold at most 20 unattached uploads. No per-account storage quota beyond these limits is in scope.
- **Pixel limit.** A 50-megapixel ceiling is assumed as a reasonable limit that accommodates modern phone cameras while preventing resource exhaustion from tiny files that decode to huge images.
- **"Full size" bound.** Opening an image "at full size" shows the image at its original resolution, capped at 4096 pixels on the longest edge. Larger originals are scaled down to that bound, which keeps the full-size view sharp on any common display while bounding storage and transfer.
- **"Unavailable" message.** Whether an author is blocked when starting an upload or when saving a post that includes new images, the interface shows the same message: "Image attachments are not available right now." The underlying responses may differ in status code, but authors never see that difference.
- **Animated images.** Because GIF animation is out of scope, animated WebP and animated PNG are rejected rather than silently reduced to a single frame.
- **Removal propagation.** "Unavailable to everyone" is met within 60 seconds to allow for short-lived caching of image responses. Copies already saved by readers' devices before removal cannot be recalled.
- **Concurrent edits.** If an author saves edits to the same post from two places, the most recent successful save determines the image set and order, consistent with how post text edits behave today.
- **Notifications and comments.** Notifications about posts are unchanged and do not include images. Comments cannot carry images.
- **Out of scope.** Video, GIF animation, image editing, cropping or filters, profile avatars, images in comments, automated content moderation, and per-account storage quotas are excluded.
