type SoundHints = {
  mozHasAudio?: boolean;
  webkitAudioDecodedByteCount?: number;
  audioTracks?: { length: number };
};

/**
 * Whether a loaded video has sound. There is no standard way to ask, and Chrome
 * only knows once it has decoded some. Browsers that cannot tell count as yes.
 */
export function hasSound(video: HTMLVideoElement): boolean {
  const hints = video as SoundHints;
  if (hints.mozHasAudio !== undefined) return hints.mozHasAudio;
  if (hints.audioTracks !== undefined) return hints.audioTracks.length > 0;
  if (hints.webkitAudioDecodedByteCount !== undefined) return hints.webkitAudioDecodedByteCount > 0;
  return true;
}
