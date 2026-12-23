export type ViewerMedia = {
  media_kind: string;
  media_type: string;
  media_urls: {
    content: string;
    preview: string;
  };
};

export type ViewerStageMedia = ViewerMedia & {
  id: string;
  name: string;
  viewer_support: string;
  metadata?: {
    image_width?: number;
    image_height?: number;
    video_width?: number;
    video_height?: number;
    video_duration?: number;
    audio_duration?: number;
  };
};

export function isTextMedia(file: { media_kind: string }): boolean {
  return file.media_kind === 'text';
}

/** Smart search looks at files through their thumbnail. */
export function canFindSimilar(file: { media_kind: string }): boolean {
  return ['photo', 'gif', 'video', 'comic'].includes(file.media_kind);
}

export function isMarkdown(file: { name: string; media_type: string }): boolean {
  return /\.(md|markdown)$/i.test(file.name) || file.media_type.toLowerCase().startsWith('text/markdown');
}

export function isAnimatedGif(file: ViewerMedia): boolean {
  return file.media_type.trim().toLowerCase() === 'image/gif';
}

export function isImageViewerMedia(file: ViewerMedia): boolean {
  return file.media_kind === 'photo' || file.media_kind === 'gif' || file.media_kind === 'image' || file.media_type.startsWith('image/');
}

export function canUseOriginalInViewer(file: ViewerMedia): boolean {
  return isImageViewerMedia(file) && Boolean(file.media_urls.content);
}

export function viewerImageSource(file: ViewerMedia, preferOriginal: boolean): string {
  if ((preferOriginal && canUseOriginalInViewer(file)) || isAnimatedGif(file)) {
    return file.media_urls.content || file.media_urls.preview;
  }
  return file.media_urls.preview;
}

export function preserveNativeViewerSize(_file: ViewerMedia): boolean {
  // Fit-to-screen is a display mode, not a media-type policy. Keep this boundary
  // explicit for now because ViewerStage consumes it, but no format opts out of fitting.
  return false;
}
