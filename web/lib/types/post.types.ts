export interface Post {
  id: number;
  title: string;
  content: string;
  tags?: string[];
  author?: string;
  created_at: string;
  updated_at: string;
  message?: string;
  comments?: Comment[];
  like_count?: number;
  /** Present only when the post has images; ordered by position. */
  images?: PostImage[];
}

/** An image attached to a post. URLs are API-relative; prefix them with /api in the browser. */
export interface PostImage {
  id: string;
  position: number;
  width: number;
  height: number;
  alt_text?: string;
  urls: { thumb: string; display: string; full: string };
}

/** A pending upload returned by POST /api/posts/images. It has no URL until attached. */
export interface PostImageUpload {
  upload_id: string;
  width: number;
  height: number;
  content_type: string;
  expires_at: string;
}

/** One entry of the images list sent when creating a post, in display order. */
export interface PostImageInput {
  upload_id: string;
  alt_text?: string;
}

export interface Comment {
  id: number;
  username: string;
  content: string;
  created_at: string;
}
