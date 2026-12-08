export type MediaPurpose = 'AUCTION_IMAGE' | 'AVATAR';

export interface HealthResponse {
  status: string;
  instance_id: string;
  server_now: string;
}

export interface UserProfile {
  id: string;
  public_id: string;
  username: string;
  nickname: string;
  avatar_media_id: string | null;
  avatar_url: string | null;
  available_balance: number;
  frozen_balance: number;
  created_at: string;
}

export interface MediaUploadResult {
  id: string;
  object_key: string;
  url: string;
  purpose: MediaPurpose;
  content_type: string;
  size_bytes: number;
}
