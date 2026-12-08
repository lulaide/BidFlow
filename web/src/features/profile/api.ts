import { apiPatch, apiPost } from '@/shared/api';
import type { MediaPurpose, MediaUploadResult, UserProfile } from '@/shared/api';

export interface UpdateProfileInput {
  nickname?: string;
  avatar_media_id?: string;
}

interface UserEnvelope {
  user: UserProfile;
}

interface MediaEnvelope {
  media: MediaUploadResult;
}

export async function updateProfile(input: UpdateProfileInput): Promise<UserProfile> {
  const data = await apiPatch<UserEnvelope>('/api/profile', input);
  return data.user;
}

export async function uploadMedia(file: File, purpose: MediaPurpose): Promise<MediaUploadResult> {
  const formData = new FormData();
  formData.append('purpose', purpose);
  formData.append('file', file);

  const data = await apiPost<MediaEnvelope>('/api/media/upload', formData);
  return data.media;
}
