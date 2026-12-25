<script lang="ts">
  import { onMount, tick, untrack, type Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import TextDocument from './TextDocument.svelte';
  import VolumeControl from './VolumeControl.svelte';
  import { cycleImmersiveView } from '$lib/stores/immersiveView';
  import { hasSound } from '$lib/utils/mediaSound';
  import { readViewerSessionPreferences, updateViewerSessionPreferences, type ViewerRotation, type ViewerScaling } from '$lib/state/viewerSessionPreferences';
  import { mediaDuration } from '$lib/utils/format';
  import { matchesShortcut, matchesShortcutCode, matchesShortcutModifiers, isEditableShortcutTarget, isInteractiveShortcutTarget } from '$lib/utils/keyboard';
  import { hasBlockingModal } from '$lib/utils/modal';
  import { isEmptyViewerTagShortcut } from '$lib/utils/viewerTagKeyRouting';
  import { isAnimatedGif, isTextMedia, preserveNativeViewerSize, type ViewerStageMedia } from '$lib/utils/media';
  import { gridThumbnail } from '$lib/utils/gridThumbnails';
  import { pendingViewerFrame, preloadViewerMediaSource, preparedViewerFrame } from '$lib/utils/viewerPreload';
  import type { ShownPicture } from '$lib/utils/pictureExtension';
  import { recordViewerPresentation, recordViewerRequest } from '$lib/utils/viewerPerformance';
  import { normalizeViewerRotation, pointOnRotated, rotateViewer, stillGeometry, viewerGeometry, viewerMediaStyle, type ViewerConfiguredFitMode, type ViewerFitMode } from '$lib/utils/viewer';

  let {
    file,
    imageSource,
    initialFitMode = 'fit_window',
    boundActualSizeToFit = true,
    initialScaling = 'smooth',
    onPrev,
    onNext,
    onPrimaryAction,
    keyboardNavigation = false,
    navigationUnit = 'file',
    closeOnFullscreenExit = false,
    onFullscreenExit,
    comicAvailable = false,
    comicEntered = false,
    comicLoading = false,
    comicPage = 0,
    comicPages = 0,
    comicError = '',
    navigationError = '',
    onToggleComic,
    onComicPageSelect,
    onPresented,
    placeholderSource = '',
    editor,
    backdrop,
    isFullscreen = $bindable(false),
    onPictureChange
  } = $props<{
    file: ViewerStageMedia;
    imageSource: string;
    initialFitMode?: ViewerConfiguredFitMode;
    boundActualSizeToFit?: boolean;
    initialScaling?: ViewerScaling;
    onPrev: () => void;
    onNext: () => void;
    onPrimaryAction?: () => void;
    keyboardNavigation?: boolean;
    navigationUnit?: string;
    closeOnFullscreenExit?: boolean;
    onFullscreenExit?: () => void;
    comicAvailable?: boolean;
    comicEntered?: boolean;
    comicLoading?: boolean;
    comicPage?: number;
    comicPages?: number;
    comicError?: string;
    navigationError?: string;
    onToggleComic?: () => void;
    onComicPageSelect?: (index: number) => void;
    onPresented?: (source: string) => void;
    /** A small still picture of the file, shown until the file itself is ready. */
    placeholderSource?: string;
    /** Takes the place of a text file while it is edited. */
    editor?: Snippet;
    /** Fills the stage behind the file in fullscreen, where nothing outside of the stage shows. */
    backdrop?: Snippet;
    isFullscreen?: boolean;
    /** What shownPicture returns may have changed. */
    onPictureChange?: () => void;
  }>();

  const initialViewerPreferences = readViewerSessionPreferences({
    preferOriginal: false,
    rotation: 0,
    fitMode: untrack(() => initialFitMode),
    scaling: untrack(() => initialScaling),
    volume: 1,
    muted: false
  });

  let stageElement = $state<HTMLDivElement | undefined>();
  let comicTransition = $state<'' | 'entering' | 'exiting'>('');
  let previousComicEntered = untrack(() => comicEntered);
  let panViewportElement = $state<HTMLDivElement | undefined>();
  let imageElement = $state<HTMLImageElement | undefined>();
  let freezeCanvasElement = $state<HTMLCanvasElement | undefined>();
  let freezeVisible = $state(false);
  let frozenStyle = $state('');
  // The canvas shows the requested file already, at its place, instead of the previous one.
  let frameLive = $state(false);
  let frameSharp = $state(false);
  // The still fades into the video, which starts with another frame.
  let frameLeaving = $state(false);
  let picturesShown = $state(0);
  let pictureRevision = 0;
  let stillTimer: ReturnType<typeof setTimeout> | undefined;
  let leavingTimer: ReturnType<typeof setTimeout> | undefined;
  let connectionLost = $state(false);
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  let retries = 0;
  let resumeAt = 0;
  let requestedAt = 0;
  let presentedGeneration = 0;
  let videoElement = $state<HTMLVideoElement | undefined>();
  let audioElement = $state<HTMLAudioElement | undefined>();
  let textDocument = $state<TextDocument | undefined>();
  let displayedFile = $state<ViewerStageMedia | undefined>();
  let displayedImageSource = $state('');
  // The preloader still downloads this image. Asking for it again would download it twice.
  let imageHeld = $state(false);
  let downloadedImage = $state('');
  let waitingForTarget = $state(false);
  let mediaError = $state('');
  let waitingTimer: ReturnType<typeof setTimeout> | undefined;
  let transitionGeneration = 0;
  let rotation = $state<number>(initialViewerPreferences.rotation);
  let fitMode = $state<ViewerFitMode>(initialViewerPreferences.fitMode);
  let scaling = $state<ViewerScaling>(initialViewerPreferences.scaling);
  let modeFeedback = $state('');
  let modeFeedbackTimer: ReturnType<typeof setTimeout> | undefined;
  let keepViewerAfterFullscreenExit = false;
  let stageWidth = $state(0);
  let stageHeight = $state(0);
  let intrinsicWidth = $state(0);
  let intrinsicHeight = $state(0);
  let videoPaused = $state(true);
  let videoTime = $state(0);
  let videoLength = $state(0);
  let videoHasSound = $state(false);
  let volume = $state(initialViewerPreferences.volume);
  let muted = $state(initialViewerPreferences.muted);
  const silent = $derived(muted || volume === 0);
  let playbackControlsIdle = $state(false);
  let playbackControlsTimer: ReturnType<typeof setTimeout> | undefined;
  let videoSeekPointerId: number | undefined;
  let videoSeekPlaybackState: { video: HTMLVideoElement; paused: boolean; muted: boolean } | undefined;
  let cursorIdle = $state(false);
  // The arrow at the side that the pointer is close to.
  let nearArrow = $state<'prev' | 'next' | undefined>();
  let cursorIdleTimer: ReturnType<typeof setTimeout> | undefined;
  let zoom = $state(1);
  let panX = $state(0);
  let panY = $state(0);
  let panDragPointerId: number | undefined;
  let panDragStartClientX = 0;
  let panDragStartClientY = 0;
  let panDragStartX = 0;
  let panDragStartY = 0;
  let panDragging = $state(false);

  const renderedFile = $derived(displayedFile ?? file);
  const renderedImageSource = $derived(displayedFile ? displayedImageSource : imageSource);
  const imageAddress = $derived(downloadedImage || renderedImageSource);
  const videoProgress = $derived(videoLength > 0 ? Math.min(100, Math.max(0, (videoTime / videoLength) * 100)) : 0);
  const comicProgress = $derived(comicPages > 0 ? Math.min(100, Math.max(0, ((comicPage + 1) / comicPages) * 100)) : 0);
  const playbackControlsActive = $derived(renderedFile.media_kind === 'video' || comicEntered);
  const quarterTurn = $derived(normalizeViewerRotation(rotation) % 180 !== 0);
  // In fullscreen the controls turn with the media and stay at its bottom edge.
  // Next to the rest of the interface they stay upright like it.
  const controlsRotation = $derived(isFullscreen ? rotation : 0);
  const controlsSideways = $derived(isFullscreen && quarterTurn);
  const controlsFrameStyle = $derived(`width:${controlsSideways ? stageHeight : stageWidth}px;height:${controlsSideways ? stageWidth : stageHeight}px;transform:translate(-50%, -50%) rotate(${controlsRotation}deg)`);
  const geometry = $derived(viewerGeometry({
    intrinsicWidth,
    intrinsicHeight,
    viewportWidth: stageWidth,
    viewportHeight: stageHeight,
    rotation,
    fitMode,
    boundActualSizeToFit,
    inset: isFullscreen ? 0 : 36,
    maxScale: preserveNativeViewerSize(renderedFile) ? 1 : Number.POSITIVE_INFINITY
  }));
  // At the top right of the cover, within the frame that the controls are in.
  const comicReadStyle = $derived.by(() => {
    if (geometry.width <= 0 || geometry.height <= 0) return '';
    const sideways = quarterTurn && !isFullscreen;
    const coverWidth = (sideways ? geometry.height : geometry.width) * zoom;
    const coverHeight = (sideways ? geometry.width : geometry.height) * zoom;
    const frameWidth = controlsSideways ? stageHeight : stageWidth;
    const frameHeight = controlsSideways ? stageWidth : stageHeight;
    return `top:${Math.max(12, (frameHeight - coverHeight) / 2 + 12)}px;right:${Math.max(12, (frameWidth - coverWidth) / 2 + 12)}px`;
  });
  const fitGeometry = $derived(viewerGeometry({
    intrinsicWidth,
    intrinsicHeight,
    viewportWidth: stageWidth,
    viewportHeight: stageHeight,
    rotation,
    fitMode: 'fit_window',
    inset: isFullscreen ? 0 : 36,
    maxScale: preserveNativeViewerSize(renderedFile) ? 1 : Number.POSITIVE_INFINITY
  }));
  const minimumZoom = $derived(fitMode === 'actual' && !boundActualSizeToFit ? Math.min(1, fitGeometry.scale) : 1);
  // Geometry carries the capped Actual-mode baseline. Scale the local ceiling inversely so
  // manual zoom preserves the same absolute 32x ceiling and can always pass back through 1:1.
  const maximumZoom = $derived(fitMode === 'actual' && boundActualSizeToFit && geometry.scale > 0 ? Math.max(32, 32 / geometry.scale) : 32);
  const panLimits = $derived(viewerPanLimits(zoom));
  const dragPanAvailable = $derived(
    renderedFile.media_kind !== 'video'
    && renderedFile.media_kind !== 'audio'
    && !renderedFile.media_type.startsWith('audio/')
    && (panLimits.x > 0.5 || panLimits.y > 0.5)
  );
  const panSurfaceStyle = $derived(`width:${stageWidth + panLimits.x * 2}px;height:${stageHeight + panLimits.y * 2}px`);
  const textShown = $derived(isTextMedia(renderedFile));
  const visualStyle = $derived(viewerMediaStyle(geometry, { zoom }));

  onMount(() => {
    const stage = stageElement;
    if (!stage) return;

    const resize = () => {
      const rect = stage.getBoundingClientRect();
      stageWidth = rect.width;
      stageHeight = rect.height;
      queueMicrotask(reconcileViewerTransform);
    };
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(stage);

    const syncFullscreen = () => {
      const wasFullscreen = isFullscreen;
      const nextFullscreen = document.fullscreenElement === stage;
      isFullscreen = nextFullscreen;
      resize();
      if (isFullscreen) scheduleCursorIdle();
      else {
        cursorIdle = false;
        if (cursorIdleTimer) clearTimeout(cursorIdleTimer);
        cursorIdleTimer = undefined;
      }
      if (wasFullscreen && !nextFullscreen && closeOnFullscreenExit) {
        if (keepViewerAfterFullscreenExit) keepViewerAfterFullscreenExit = false;
        else onFullscreenExit?.();
      }
    };
    document.addEventListener('fullscreenchange', syncFullscreen);
    return () => {
      observer.disconnect();
      document.removeEventListener('fullscreenchange', syncFullscreen);
      if (playbackControlsTimer) clearTimeout(playbackControlsTimer);
      if (cursorIdleTimer) clearTimeout(cursorIdleTimer);
      if (modeFeedbackTimer) clearTimeout(modeFeedbackTimer);
      if (waitingTimer) clearTimeout(waitingTimer);
      clearTimeout(stillTimer);
      clearTimeout(leavingTimer);
      clearTimeout(retryTimer);
    };
  });

  function viewerSupportsFile(target: ViewerStageMedia) {
    return target.viewer_support === 'supported';
  }

  function unsupportedViewerMessage(target: ViewerStageMedia) {
    return `No viewer is available for this file type (${target.media_type}).`;
  }

  function clearWaitingTimer() {
    if (waitingTimer) clearTimeout(waitingTimer);
    waitingTimer = undefined;
  }

  function armWaitingTimer(generation: number) {
    clearWaitingTimer();
    waitingTimer = setTimeout(() => {
      if (generation === transitionGeneration) waitingForTarget = true;
    }, frameLive ? 700 : 300);
  }

  function rendersAsImage(target: ViewerStageMedia) {
    return viewerSupportsFile(target) && target.media_kind !== 'video' && target.media_kind !== 'audio' && !target.media_type.startsWith('audio/') && !isTextMedia(target);
  }

  /** The device pixels that a file can take up here. */
  export function frameBox() {
    const inset = isFullscreen ? 0 : 36;
    const dpr = Math.max(1, Math.min(2, window.devicePixelRatio || 1));
    const width = Math.max(1, Math.round((stageWidth - inset * 2) * dpr));
    const height = Math.max(1, Math.round((stageHeight - inset * 2) * dpr));
    return quarterTurn ? { width: height, height: width } : { width, height };
  }

  export function enterFullscreen() {
    void stageElement?.requestFullscreen().catch(() => undefined);
  }

  /** The picture on the screen: null without any, undefined while the last one stands in for the next. */
  export function shownPicture(): ShownPicture | null | undefined {
    const held = freezeVisible && !frameLeaving;
    if (held && !frameLive) return undefined;
    // Around something that moves, surroundings that look like a part of it are a distraction.
    if (!stageElement || textShown || mediaError || !rendersAsImage(renderedFile) || isAnimatedGif(renderedFile)) return null;
    const source = held ? freezeCanvasElement : imageElement;
    if (!source || geometry.width <= 0 || geometry.height <= 0) return undefined;
    if (source instanceof HTMLImageElement && !(source.complete && source.naturalWidth > 0 && imageMatchesCurrentSource(source))) return undefined;
    return {
      source,
      revision: pictureRevision,
      box: source.getBoundingClientRect(),
      clip: stageElement.getBoundingClientRect(),
      turns: normalizeViewerRotation(rotation) / 90
    };
  }

  $effect(() => {
    if (!onPictureChange) return;
    // Everything that moves the picture or puts another one in its place.
    void [visualStyle, panSurfaceStyle, panX, panY, stageWidth, stageHeight, isFullscreen, freezeVisible, frameLive, frameSharp, frameLeaving, picturesShown, textShown, mediaError, renderedFile, renderedImageSource];
    untrack(onPictureChange);
  });

  function hideFrame() {
    clearTimeout(leavingTimer);
    frameLeaving = false;
    freezeVisible = false;
    frameLive = false;
    frameSharp = false;
  }

  type Picture = { image: CanvasImageSource; pixelWidth: number; pixelHeight: number; width: number; height: number };

  function showPicture(picture: Picture, sharp: boolean) {
    const canvas = freezeCanvasElement;
    const context = canvas?.getContext('2d');
    if (!canvas || !context) return false;
    clearTimeout(leavingTimer);
    frameLeaving = false;
    canvas.width = picture.pixelWidth;
    canvas.height = picture.pixelHeight;
    context.drawImage(picture.image, 0, 0, canvas.width, canvas.height);
    pictureRevision += 1;
    intrinsicWidth = picture.width;
    intrinsicHeight = picture.height;
    frameLive = true;
    frameSharp = sharp;
    freezeVisible = true;
    return true;
  }

  function preparedPicture(fileID: string, source: string): Picture | undefined {
    const frame = preparedViewerFrame(fileID, source);
    return frame && { image: frame.bitmap, pixelWidth: frame.bitmap.width, pixelHeight: frame.bitmap.height, width: frame.width, height: frame.height };
  }

  function storedSize(target: ViewerStageMedia) {
    return {
      width: target.metadata?.image_width ?? target.metadata?.video_width ?? 0,
      height: target.metadata?.image_height ?? target.metadata?.video_height ?? 0
    };
  }

  function installMetadataGeometry(target: ViewerStageMedia) {
    const { width, height } = storedSize(target);
    if (width <= 0 || height <= 0) return;
    intrinsicWidth = width;
    intrinsicHeight = height;
  }

  /** Shows a small picture of the file at the place and size that the file will have. */
  function showStill(target: ViewerStageMedia) {
    // Comic pages have no picture of their own.
    if (!placeholderSource) return false;
    const grid = gridThumbnail(target.id);
    const still = (target.media_kind === 'video' ? preparedPicture(target.id, target.media_urls.preview) : undefined)
      ?? preparedPicture(target.id, placeholderSource)
      ?? (grid && { image: grid, pixelWidth: grid.naturalWidth, pixelHeight: grid.naturalHeight, width: grid.naturalWidth, height: grid.naturalHeight });
    return Boolean(still) && showPicture({ ...still!, ...stillGeometry(storedSize(target), still!) }, false);
  }

  function loadStill(target: ViewerStageMedia, source: string, generation: number) {
    if (!source || !placeholderSource) return;
    void preloadViewerMediaSource(target, source, { still: true, frameBox: frameBox() }).then(() => {
      if (generation === transitionGeneration && generation !== presentedGeneration && !frameSharp && (!mediaError || connectionLost)) showStill(target);
    }).catch(() => undefined);
  }

  /** A video usually starts at once. Its still, from later in the video, would only flash by. */
  function awaitVideo(target: ViewerStageMedia, generation: number) {
    stillTimer = setTimeout(() => {
      if (generation !== transitionGeneration || generation === presentedGeneration || frameSharp) return;
      if (!showStill(target)) loadStill(target, placeholderSource, generation);
      loadStill(target, target.media_urls.preview, generation);
    }, 250);
  }

  function takeDownload(target: ViewerStageMedia, source: string, generation: number) {
    const image = rendersAsImage(target);
    // Everything from the server goes through the preloader, so that it can show again
    // later without another download. Files that are not uploaded yet are here already.
    if (image && source && !source.startsWith('blob:')) {
      void preloadViewerMediaSource(target, source, { current: true, frameBox: frameBox() }).catch(() => undefined);
    }
    const running = image ? pendingViewerFrame(target.id, source) : undefined;
    imageHeld = Boolean(running);
    downloadedImage = image ? preparedViewerFrame(target.id, source)?.url ?? '' : '';
    if (!running) return;
    const finish = () => {
      if (generation !== transitionGeneration) return;
      const picture = preparedPicture(target.id, source);
      if (picture) {
        downloadedImage = preparedViewerFrame(target.id, source)?.url ?? '';
        connectionLost = false;
        if (showPicture(picture, true)) announceFrame(generation, source);
      }
      imageHeld = false;
    };
    void running.then(finish);
  }

  function announceFrame(generation: number, source: string) {
    clearWaitingTimer();
    waitingForTarget = false;
    requestAnimationFrame(() => {
      if (generation !== transitionGeneration) return;
      recordViewerPresentation(generation);
      onPresented?.(source);
    });
  }

  $effect(() => {
    const targetFile = file;
    const targetImageSource = imageSource;
    // Only a new requested file/source starts a transition. Internal presentation
    // state must not rerun this effect and cancel its pending-media timer.
    return untrack(() => {
    const generation = ++transitionGeneration;
    recordViewerRequest(generation);
    requestedAt = performance.now();
    clearTimeout(stillTimer);
    clearTimeout(retryTimer);
    connectionLost = false;
    retries = 0;
    resumeAt = 0;
    takeDownload(targetFile, targetImageSource, generation);
    clearWaitingTimer();
    waitingForTarget = false;
    mediaError = viewerSupportsFile(targetFile) ? '' : unsupportedViewerMessage(targetFile);

    if (!displayedFile) {
      displayedFile = targetFile;
      displayedImageSource = targetImageSource;
      if (!viewerSupportsFile(targetFile)) {
        hideFrame();
        intrinsicWidth = 0;
        intrinsicHeight = 0;
        return;
      }
      if (targetFile.media_kind === 'video') awaitVideo(targetFile, generation);
      else if (rendersAsImage(targetFile) && !showStill(targetFile)) loadStill(targetFile, placeholderSource, generation);
      armWaitingTimer(generation);
      return () => { if (generation === transitionGeneration) clearWaitingTimer(); };
    }
    if (displayedFile.id === targetFile.id && displayedImageSource === targetImageSource) return;

    const sameFile = displayedFile.id === targetFile.id;
    const rendersImage = rendersAsImage(targetFile);
    const video = viewerSupportsFile(targetFile) && targetFile.media_kind === 'video';
    // A frame that was prepared from the file itself, or else a still of another file than this one.
    const prepared = rendersImage || video ? preparedPicture(targetFile.id, video ? targetFile.media_urls.content : targetImageSource) : undefined;
    const framed = prepared ? showPicture(prepared, true) : rendersImage && !sameFile && showStill(targetFile);
    if (!framed) {
      if (rendersImage || video) {
        // Once rapid navigation has frozen a committed frame, keep that exact snapshot until the
        // latest requested target is presentable. Re-freezing from an in-flight <img> can capture
        // obsolete pixels using newer geometry and reintroduce the #170 stretch/overlap artifact.
        if (!freezeVisible) freezePresentedMedia();
        else if (frameLive) {
          frozenStyle = visualStyle;
          frameLive = false;
          frameSharp = false;
          frameLeaving = false;
        }
        installMetadataGeometry(targetFile);
      } else hideFrame();
    }

    // Speculative media preload must never gate navigation. The actual video/audio element owns
    // readiness and error reporting, so install every target immediately and let its native media
    // lifecycle clear the short loading state just as image load/error does below.
    displayedFile = targetFile;
    displayedImageSource = targetImageSource;
    if (!viewerSupportsFile(targetFile)) {
      clearWaitingTimer();
      waitingForTarget = false;
      hideFrame();
      intrinsicWidth = 0;
      intrinsicHeight = 0;
      return;
    }
    if (framed && frameSharp && rendersImage) announceFrame(generation, targetImageSource);
    else armWaitingTimer(generation);
    if (video) awaitVideo(targetFile, generation);
    else if (rendersImage && !framed && !sameFile) loadStill(targetFile, placeholderSource, generation);
    return () => { if (generation === transitionGeneration) clearWaitingTimer(); };
    });
  });

  $effect(() => {
    const nextFile = renderedFile;
    renderedImageSource;
    // Pictures install the size that the metadata tells while the canvas covers them.
    // Other media waits for its own metadata, unless a still picture shows in its place.
    untrack(() => {
      if (rendersAsImage(nextFile) || frameLive) return;
      intrinsicWidth = 0;
      intrinsicHeight = 0;
    });
    zoom = 1;
    panX = 0;
    panY = 0;
    videoPaused = true;
    videoTime = 0;
    videoLength = 0;
    if (nextFile.media_kind === 'video') showPlaybackControls();
    else if (!comicEntered && playbackControlsTimer) {
      clearTimeout(playbackControlsTimer);
      playbackControlsTimer = undefined;
      playbackControlsIdle = false;
    }
  });

  function freezePresentedMedia() {
    const media = imageElement ?? videoElement;
    const canvas = freezeCanvasElement;
    const ready = media instanceof HTMLVideoElement ? media.readyState >= 2 : media && media.naturalWidth > 0;
    if (!media || !ready || !canvas || geometry.width <= 0 || geometry.height <= 0) return;

    const dpr = Math.max(1, Math.min(2, window.devicePixelRatio || 1));
    canvas.width = Math.max(1, Math.round(geometry.width * dpr));
    canvas.height = Math.max(1, Math.round(geometry.height * dpr));
    const context = canvas.getContext('2d');
    if (!context) return;
    try {
      context.clearRect(0, 0, canvas.width, canvas.height);
      context.imageSmoothingEnabled = scaling !== 'nearest';
      context.drawImage(media, 0, 0, canvas.width, canvas.height);
    } catch {
      return;
    }

    frozenStyle = visualStyle;
    frameLive = false;
    frameSharp = false;
    freezeVisible = true;
  }

  function imageMatchesCurrentSource(image: HTMLImageElement) {
    if (!imageAddress) return false;
    try {
      return image.currentSrc === new URL(imageAddress, document.baseURI).href;
    } catch {
      return image.currentSrc === imageAddress;
    }
  }

  function syncImage(event: Event) {
    const image = event.currentTarget;
    if (!(image instanceof HTMLImageElement) || !imageMatchesCurrentSource(image)) return;
    const generation = transitionGeneration;
    const source = renderedImageSource;
    intrinsicWidth = image.naturalWidth;
    intrinsicHeight = image.naturalHeight;
    clearWaitingTimer();
    waitingForTarget = false;
    mediaError = '';
    connectionLost = false;
    // Keep the frozen old pixels until the next paint after the *latest* target load. Stale
    // completions from sources superseded by rapid navigation must never release the freeze.
    const reveal = () => requestAnimationFrame(() => {
      if (generation !== transitionGeneration || !imageMatchesCurrentSource(image)) return;
      presentedGeneration = generation;
      picturesShown += 1;
      pictureRevision += 1;
      hideFrame();
      recordViewerPresentation(generation);
      onPresented?.(source);
    });
    if (!frameLive) {
      reveal();
      return;
    }
    // The file shows already. Painting a large original holds back the frames after it, so
    // someone who steps on quickly must not have to wait for one.
    const settle = frameSharp && !isAnimatedGif(renderedFile) ? 150 - (performance.now() - requestedAt) : 0;
    setTimeout(() => {
      if (generation !== transitionGeneration || !imageMatchesCurrentSource(image)) return;
      image.decode().then(reveal, reveal);
    }, Math.max(0, settle));
  }

  function syncImageError(event: Event) {
    const image = event.currentTarget;
    if (!(image instanceof HTMLImageElement) || !imageMatchesCurrentSource(image)) return;
    void mediaFailed(renderedImageSource);
  }

  const mediaMissing = 'Media file could not be loaded. It may be missing from disk.';

  /** Tells a file that cannot be shown from a server that does not answer. */
  async function serverAnswers(source: string) {
    if (source.startsWith('blob:')) return true;
    try {
      const response = await fetch(source, { headers: { Range: 'bytes=0-0' } });
      void response.body?.cancel();
      return ![502, 503, 504].includes(response.status);
    } catch {
      return false;
    }
  }

  async function mediaFailed(source: string) {
    const generation = transitionGeneration;
    const target = renderedFile;
    const answers = await serverAnswers(source);
    if (generation !== transitionGeneration) return;
    clearWaitingTimer();
    clearTimeout(stillTimer);
    waitingForTarget = false;
    mediaError = answers ? mediaMissing : '';
    connectionLost = !answers;
    // The previous file never stands in for the current one, but a still of the file itself may stay.
    if (answers || !frameLive) {
      hideFrame();
      intrinsicWidth = 0;
      intrinsicHeight = 0;
      if (!answers) showStill(target);
    }
    if (!answers) retryTimer = setTimeout(retryMedia, Math.min(15000, 2000 * 2 ** retries++));
  }

  async function retryMedia() {
    clearTimeout(retryTimer);
    if (!connectionLost) return;
    const generation = transitionGeneration;
    const playable = videoElement ?? audioElement;
    if (playable) {
      playable.load();
      return;
    }
    // Without an address in between, the image would not load the same one again.
    imageHeld = true;
    await tick();
    if (generation === transitionGeneration) takeDownload(renderedFile, renderedImageSource, generation);
  }

  function syncTextPresented() {
    clearWaitingTimer();
    waitingForTarget = false;
    mediaError = '';
    recordViewerPresentation(transitionGeneration);
    onPresented?.(renderedImageSource);
  }

  function syncTextError() {
    clearWaitingTimer();
    waitingForTarget = false;
    mediaError = 'Media file could not be loaded. It may be missing from disk.';
  }

  function playableMatchesCurrentSource(media: HTMLMediaElement) {
    const source = renderedFile.media_urls.content;
    if (!source) return false;
    try {
      return media.currentSrc === new URL(source, document.baseURI).href;
    } catch {
      return media.currentSrc === source;
    }
  }

  function markPlayablePresented(media: HTMLMediaElement) {
    if (!playableMatchesCurrentSource(media)) return;
    const generation = transitionGeneration;
    clearWaitingTimer();
    waitingForTarget = false;
    mediaError = '';
    connectionLost = false;
    if (resumeAt > 0) media.currentTime = resumeAt;
    resumeAt = 0;
    recordViewerPresentation(generation);
    onPresented?.(renderedImageSource);
  }

  function syncVideo() {
    const video = videoElement;
    if (!video) return;
    if (video.videoWidth > 0 && video.videoHeight > 0) {
      intrinsicWidth = video.videoWidth;
      intrinsicHeight = video.videoHeight;
    }
    videoPaused = video.paused;
    videoTime = video.currentTime;
    videoLength = Number.isFinite(video.duration) ? video.duration : 0;
    videoHasSound = hasSound(video);
  }

  // Audio files have the browser's own controls, which share the volume.
  $effect(() => {
    for (const media of [videoElement, audioElement]) {
      if (!media) continue;
      media.volume = volume;
      media.muted = muted;
    }
  });

  function toggleMute() {
    // Turning the sound on has to be audible, also after sliding down to zero.
    setVolume(volume || 0.5, !silent);
  }

  function setVolume(nextVolume: number, nextMuted: boolean) {
    if (nextVolume === volume && nextMuted === muted) return;
    volume = nextVolume;
    muted = nextMuted;
    updateViewerSessionPreferences({ volume, muted });
    showPlaybackControls();
  }

  function syncVideoPresented(event: Event) {
    syncVideo();
    const media = event.currentTarget;
    if (media instanceof HTMLVideoElement) markPlayablePresented(media);
  }

  function syncAudioPresented(event: Event) {
    const media = event.currentTarget;
    if (media instanceof HTMLAudioElement) markPlayablePresented(media);
  }

  function syncVideoFrame() {
    syncVideo();
    const video = videoElement;
    const generation = transitionGeneration;
    if (!video || !playableMatchesCurrentSource(video)) return;
    // Too late for a still to help.
    clearTimeout(stillTimer);
    presentedGeneration = generation;
    picturesShown += 1;
    // A prepared first frame looks like the video itself, which plays already: holding it
    // any longer would make the video stall and then jump.
    if (!frameLive || frameSharp) {
      hideFrame();
      return;
    }
    let shown = false;
    const show = () => {
      if (shown || generation !== transitionGeneration) return;
      shown = true;
      frameLeaving = true;
      leavingTimer = setTimeout(hideFrame, 160);
    };
    // The data is there before the picture is on the screen.
    if (typeof video.requestVideoFrameCallback === 'function') video.requestVideoFrameCallback(show);
    requestAnimationFrame(() => requestAnimationFrame(show));
  }

  function syncPlayableError(event: Event) {
    const media = event.currentTarget;
    if (!(media instanceof HTMLMediaElement) || !playableMatchesCurrentSource(media)) return;
    if (media.currentTime > 0) resumeAt = media.currentTime;
    void mediaFailed(renderedFile.media_urls.content);
  }

  function revealPlaybackControls() {
    playbackControlsIdle = false;
    if (playbackControlsTimer) clearTimeout(playbackControlsTimer);
    playbackControlsTimer = setTimeout(() => {
      playbackControlsIdle = true;
      playbackControlsTimer = undefined;
    }, 2000);
  }

  function showPlaybackControls() {
    if (!playbackControlsActive) return;
    revealPlaybackControls();
  }

  $effect(() => {
    const nextComicEntered = comicEntered;
    if (nextComicEntered === previousComicEntered) return;
    previousComicEntered = nextComicEntered;
    comicTransition = nextComicEntered ? 'entering' : 'exiting';
    if (nextComicEntered) revealPlaybackControls();
    const timer = setTimeout(() => { comicTransition = ''; }, 520);
    return () => clearTimeout(timer);
  });

  function seekComicAt(event: MouseEvent, control: HTMLElement) {
    if (!comicEntered || comicPages <= 0 || !onComicPageSelect) return;
    const rect = control.getBoundingClientRect();
    if (!rect.width) return;
    const ratio = Math.max(0, Math.min(0.999999, pointOnRotated(rect, event.clientX, event.clientY, controlsRotation).x));
    onComicPageSelect(Math.min(comicPages - 1, Math.floor(ratio * comicPages)));
    showPlaybackControls();
  }

  function seekComic(event: MouseEvent) {
    restoreStageFocusAfterPointer(event);
    const control = event.currentTarget;
    if (control instanceof HTMLElement) seekComicAt(event, control);
  }

  async function togglePlayback() {
    const media = videoElement ?? audioElement;
    if (!media) return;
    if (media.paused) await media.play();
    else media.pause();
  }

  function scheduleCursorIdle(event?: PointerEvent) {
    cursorIdle = false;
    if (cursorIdleTimer) clearTimeout(cursorIdleTimer);
    cursorIdleTimer = undefined;
    if (!isFullscreen) return;
    const target = event?.target;
    if (target instanceof Element && target.closest('.lightbox-video-controls')) return;
    cursorIdleTimer = setTimeout(() => {
      cursorIdle = true;
      cursorIdleTimer = undefined;
    }, 1000);
  }

  function handleStagePointerMove(event: PointerEvent) {
    scheduleCursorIdle(event);
    const rect = stageElement?.getBoundingClientRect();
    if (!rect) return;
    const arrowDistance = Math.min(180, Math.max(90, rect.width * 0.15));
    nearArrow = event.clientX - rect.left <= arrowDistance ? 'prev' : rect.right - event.clientX <= arrowDistance ? 'next' : undefined;
    if (!playbackControlsActive) return;
    const height = controlsSideways ? rect.width : rect.height;
    const revealDistance = Math.min(160, Math.max(80, height * 0.22));
    if (pointOnRotated(rect, event.clientX, event.clientY, controlsRotation).y >= 1 - revealDistance / height) showPlaybackControls();
  }

  function handleControlsPointerEnter(event: PointerEvent) {
    showPlaybackControls();
    scheduleCursorIdle(event);
  }

  function seekPlayback(deltaSeconds: number) {
    const media = videoElement ?? audioElement;
    if (!media || !Number.isFinite(media.duration) || media.duration <= 0) return false;
    media.currentTime = Math.max(0, Math.min(media.duration, media.currentTime + deltaSeconds));
    if (media === videoElement) syncVideo();
    return true;
  }

  function viewerPanLimits(nextZoom: number) {
    const renderedWidth = (quarterTurn ? geometry.height : geometry.width) * nextZoom;
    const renderedHeight = (quarterTurn ? geometry.width : geometry.height) * nextZoom;
    const inset = isFullscreen ? 0 : 36;
    const viewportWidth = Math.max(0, stageWidth - inset * 2);
    const viewportHeight = Math.max(0, stageHeight - inset * 2);
    return {
      x: Math.max(0, (renderedWidth - viewportWidth) / 2),
      y: Math.max(0, (renderedHeight - viewportHeight) / 2)
    };
  }

  function clampViewerPan(nextX: number, nextY: number, nextZoom: number) {
    const limits = viewerPanLimits(nextZoom);
    return {
      x: Math.max(-limits.x, Math.min(limits.x, nextX)),
      y: Math.max(-limits.y, Math.min(limits.y, nextY))
    };
  }

  function syncNativePan() {
    const viewport = panViewportElement;
    if (!viewport) return;
    const limits = viewerPanLimits(zoom);
    viewport.scrollLeft = limits.x - panX;
    viewport.scrollTop = limits.y - panY;
  }

  function syncPanFromNativeScroll() {
    const viewport = panViewportElement;
    if (!viewport) return;
    const limits = viewerPanLimits(zoom);
    panX = limits.x - viewport.scrollLeft;
    panY = limits.y - viewport.scrollTop;
  }

  function beginPanDrag(event: PointerEvent) {
    const viewport = panViewportElement;
    if (event.button !== 0 || !dragPanAvailable || !viewport) return;
    event.preventDefault();
    stageElement?.focus({ preventScroll: true });
    panDragPointerId = event.pointerId;
    panDragStartClientX = event.clientX;
    panDragStartClientY = event.clientY;
    panDragStartX = panX;
    panDragStartY = panY;
    panDragging = true;
    viewport.setPointerCapture(event.pointerId);
  }

  function dragPan(event: PointerEvent) {
    if (panDragPointerId !== event.pointerId) return;
    event.preventDefault();
    const clamped = clampViewerPan(
      panDragStartX + event.clientX - panDragStartClientX,
      panDragStartY + event.clientY - panDragStartClientY,
      zoom
    );
    panX = clamped.x;
    panY = clamped.y;
    syncNativePan();
  }

  function endPanDrag(event: PointerEvent) {
    if (panDragPointerId !== event.pointerId) return;
    event.preventDefault();
    const viewport = panViewportElement;
    if (viewport?.hasPointerCapture(event.pointerId)) viewport.releasePointerCapture(event.pointerId);
    panDragPointerId = undefined;
    panDragging = false;
  }

  function losePanDragCapture(event: PointerEvent) {
    if (panDragPointerId !== event.pointerId) return;
    panDragPointerId = undefined;
    panDragging = false;
  }

  function reconcileViewerTransform() {
    const nextZoom = Math.max(minimumZoom, zoom);
    const clamped = clampViewerPan(panX, panY, nextZoom);
    zoom = nextZoom;
    panX = clamped.x;
    panY = clamped.y;
    queueMicrotask(syncNativePan);
  }

  function resetViewerTransform() {
    zoom = 1;
    panX = 0;
    panY = 0;
    queueMicrotask(syncNativePan);
  }

  const configuredFitModes: ViewerConfiguredFitMode[] = ['fit_window', 'fit_down_only', 'original_size_if_fit'];

  function fitModeLabel(mode: ViewerFitMode) {
    if (mode === 'fit_window') return 'Fit window';
    if (mode === 'fit_down_only') return 'Fit down only';
    if (mode === 'original_size_if_fit') return 'Original size if it fits';
    return 'Actual size';
  }

  function showFeedback(text: string) {
    modeFeedback = text;
    if (modeFeedbackTimer) clearTimeout(modeFeedbackTimer);
    modeFeedbackTimer = setTimeout(() => { modeFeedback = ''; modeFeedbackTimer = undefined; }, 1100);
  }

  function setFitMode(mode: ViewerFitMode, announce = false) {
    fitMode = mode;
    updateViewerSessionPreferences({ fitMode });
    resetViewerTransform();
    if (announce) showFeedback(fitModeLabel(fitMode));
  }

  function cycleFitMode() {
    const current = configuredFitModes.indexOf(fitMode as ViewerConfiguredFitMode);
    setFitMode(configuredFitModes[(current + 1 + configuredFitModes.length) % configuredFitModes.length], true);
  }

  function toggleScaling() {
    scaling = scaling === 'nearest' ? 'smooth' : 'nearest';
    updateViewerSessionPreferences({ scaling });
    showFeedback(scaling === 'nearest' ? 'Nearest-neighbor scaling' : 'Smooth scaling');
  }

  function handleViewerWheel(event: WheelEvent) {
    if (renderedFile.media_kind === 'audio' || renderedFile.media_type.startsWith('audio/')) return;
    const stage = stageElement;
    const viewport = panViewportElement;
    if (!stage || !viewport) return;

    if (event.ctrlKey) {
      event.preventDefault();
      const nextZoom = Math.max(minimumZoom, Math.min(maximumZoom, zoom * Math.exp(-event.deltaY * 0.0075)));
      if (Math.abs(nextZoom - zoom) < 0.0001) return;
      const rect = stage.getBoundingClientRect();
      const pointerX = event.clientX - (rect.left + rect.width / 2);
      const pointerY = event.clientY - (rect.top + rect.height / 2);
      const ratio = nextZoom / zoom;
      const anchoredX = pointerX - (pointerX - panX) * ratio;
      const anchoredY = pointerY - (pointerY - panY) * ratio;
      const clamped = clampViewerPan(anchoredX, anchoredY, nextZoom);
      zoom = nextZoom;
      panX = clamped.x;
      panY = clamped.y;
      queueMicrotask(syncNativePan);
      return;
    }

    if (zoom <= minimumZoom + 0.0001) return;
    if (!event.altKey) return;
    event.preventDefault();
    viewport.scrollBy({ left: event.deltaY + event.deltaX, top: 0, behavior: 'auto' });
  }

  async function toggleFullscreen() {
    const stage = stageElement;
    if (!stage) return;
    const exiting = document.fullscreenElement === stage;
    if (exiting && closeOnFullscreenExit) keepViewerAfterFullscreenExit = true;
    try {
      if (exiting) await document.exitFullscreen();
      else await stage.requestFullscreen();
    } catch {
      if (exiting) keepViewerAfterFullscreenExit = false;
      // Browsers may deny fullscreen without a user gesture; keyboard/button use normally qualifies.
    }
  }

  function restoreStageFocusAfterPointer(event: MouseEvent) {
    if (event.detail <= 0) return;
    queueMicrotask(() => stageElement?.focus({ preventScroll: true }));
  }

  function rotateViewerAndReconcile(direction: 'left' | 'right') {
    rotation = rotateViewer(rotation, direction);
    updateViewerSessionPreferences({ rotation: normalizeViewerRotation(rotation) as ViewerRotation });
    queueMicrotask(reconcileViewerTransform);
  }

  function handleViewerKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || hasBlockingModal() || !(matchesShortcutModifiers(event) || matchesShortcutModifiers(event, { shift: true }))) return;
    const target = event.target;
    const shiftedArrow = matchesShortcut(event, 'ArrowLeft', { shift: true }) || matchesShortcut(event, 'ArrowRight', { shift: true });
    const emptyViewerTagInput = target instanceof HTMLInputElement
      && target.id === 'tags-' + renderedFile.id
      && target.value === '';
    const delegatedTagKey = isEmptyViewerTagShortcut(event, renderedFile.id);
    if (isEditableShortcutTarget(target) && !(shiftedArrow && emptyViewerTagInput) && !delegatedTagKey) return;
    const targetInsideStage = target instanceof Node && Boolean(stageElement?.contains(target));
    if (targetInsideStage && isInteractiveShortcutTarget(target)) return;

    if (matchesShortcut(event, 'Escape') && isFullscreen) {
      event.preventDefault();
      event.stopPropagation();
      void document.exitFullscreen();
      return;
    }

    if (onPrimaryAction && (matchesShortcutCode(event, 'Space') || matchesShortcut(event, 'Enter'))) {
      if (isInteractiveShortcutTarget(target) && !delegatedTagKey) return;
      event.preventDefault();
      event.stopPropagation();
      onPrimaryAction();
      return;
    }

    if (shiftedArrow) {
      const delta = event.key === 'ArrowLeft' ? -5 : 5;
      if (seekPlayback(delta)) {
        event.preventDefault();
        event.stopPropagation();
        return;
      }
      // Shift+arrow is reserved for seeking, even if the current media cannot seek.
      return;
    }

    if (!matchesShortcutModifiers(event)) return;

    if (keyboardNavigation && (matchesShortcut(event, 'ArrowLeft') || matchesShortcut(event, 'k'))) {
      event.preventDefault();
      event.stopPropagation();
      onPrev();
      return;
    }
    if (keyboardNavigation && (matchesShortcut(event, 'ArrowRight') || matchesShortcut(event, 'j'))) {
      event.preventDefault();
      event.stopPropagation();
      onNext();
      return;
    }

    const key = event.key.toLowerCase();
    if (editor && key !== 'f') return;
    if (key === 'i') {
      event.preventDefault();
      event.stopPropagation();
      showFeedback(`Immersive: ${cycleImmersiveView(isFullscreen)}`);
      return;
    }
    if (textShown && key !== 'f') {
      // Fitting, scaling and rotating are for pictures. Text scrolls instead.
      if (textDocument?.scrollByKey(event)) {
        event.preventDefault();
        event.stopPropagation();
      }
      return;
    }
    if (key === 's') {
      event.preventDefault();
      event.stopPropagation();
      toggleScaling();
      return;
    }
    if (key === 'v') {
      event.preventDefault();
      event.stopPropagation();
      cycleFitMode();
      return;
    }
    if (key === 'f') {
      event.preventDefault();
      event.stopPropagation();
      void toggleFullscreen();
      return;
    }
    if (key === 'r') {
      event.preventDefault();
      event.stopPropagation();
      rotateViewerAndReconcile('right');
      return;
    }
    if (key === 'l') {
      event.preventDefault();
      event.stopPropagation();
      rotateViewerAndReconcile('left');
      return;
    }
    if (key === 'm' && (videoElement || audioElement)) {
      event.preventDefault();
      event.stopPropagation();
      if (audioElement || videoHasSound) toggleMute();
      return;
    }
    if (event.key === '1') {
      event.preventDefault();
      event.stopPropagation();
      setFitMode('fit_window', true);
      return;
    }
    if (event.key === '2') {
      event.preventDefault();
      event.stopPropagation();
      setFitMode('actual', true);
      return;
    }
    if (event.code === 'Space') {
      event.preventDefault();
      event.stopPropagation();
      if (videoElement || audioElement) void togglePlayback();
      else stageElement?.focus({ preventScroll: true });
    }
  }

  function seekVideoAt(event: MouseEvent, control: HTMLElement) {
    const video = videoElement;
    if (!video || !videoLength) return;
    const rect = control.getBoundingClientRect();
    if (!rect.width) return;
    video.currentTime = Math.max(0, Math.min(videoLength, pointOnRotated(rect, event.clientX, event.clientY, controlsRotation).x * videoLength));
    syncVideo();
  }

  function seekVideo(event: MouseEvent) {
    restoreStageFocusAfterPointer(event);
    const control = event.currentTarget;
    if (control instanceof HTMLElement) seekVideoAt(event, control);
  }

  function beginVideoSeek(event: PointerEvent) {
    if (event.button !== 0) return;
    const control = event.currentTarget;
    const video = videoElement;
    if (!(control instanceof HTMLElement) || !video || !videoLength) return;
    event.preventDefault();
    restoreStageFocusAfterPointer(event);
    videoSeekPointerId = event.pointerId;
    videoSeekPlaybackState = { video, paused: video.paused, muted: video.muted };
    video.muted = true;
    video.pause();
    syncVideo();
    control.setPointerCapture(event.pointerId);
    seekVideoAt(event, control);
  }

  function dragVideoSeek(event: PointerEvent) {
    if (videoSeekPointerId !== event.pointerId) return;
    const control = event.currentTarget;
    if (control instanceof HTMLElement) seekVideoAt(event, control);
  }

  function restoreVideoSeekPlayback() {
    const playbackState = videoSeekPlaybackState;
    videoSeekPlaybackState = undefined;
    if (!playbackState) return;
    playbackState.video.muted = playbackState.muted;
    if (!playbackState.paused) void playbackState.video.play().catch(() => {});
    if (playbackState.video === videoElement) syncVideo();
  }

  function endVideoSeek(event: PointerEvent) {
    if (videoSeekPointerId !== event.pointerId) return;
    const control = event.currentTarget;
    videoSeekPointerId = undefined;
    if (control instanceof HTMLElement) {
      seekVideoAt(event, control);
      if (control.hasPointerCapture(event.pointerId)) control.releasePointerCapture(event.pointerId);
    }
    restoreVideoSeekPlayback();
  }

  function loseVideoSeekCapture(event: PointerEvent) {
    if (videoSeekPointerId !== event.pointerId) return;
    videoSeekPointerId = undefined;
    restoreVideoSeekPlayback();
  }

  function clock(seconds: number) {
    if (!Number.isFinite(seconds) || seconds < 0) return '0:00';
    const whole = Math.floor(seconds);
    return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, '0')}`;
  }
</script>

<svelte:window onkeydown={handleViewerKeydown} ononline={() => void retryMedia()} />

<!-- Pointer motion only tracks fullscreen cursor idleness; keyboard viewer controls are handled globally. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div bind:this={stageElement} class:fullscreen={isFullscreen} class:waiting={waitingForTarget} class:cursor-idle={isFullscreen && cursorIdle} class:comic-reading={comicEntered} class:entering={comicTransition === 'entering'} class:exiting={comicTransition === 'exiting'} class:nearest-scaling={scaling === 'nearest'} class="lightbox-stage viewer-stage" tabindex="-1" aria-busy={waitingForTarget} onpointermove={handleStagePointerMove} onpointerleave={() => (nearArrow = undefined)}>
  {#if isFullscreen}{@render backdrop?.()}{/if}
  <!-- Drag panning supplements native viewport scrolling; an interactive ARIA role would misdescribe this surface. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    bind:this={panViewportElement}
    class="viewer-pan-viewport"
    class:pannable={dragPanAvailable}
    class:dragging={panDragging}
    onwheel={handleViewerWheel}
    onscroll={syncPanFromNativeScroll}
    onpointerdown={beginPanDrag}
    onpointermove={dragPan}
    onpointerup={endPanDrag}
    onpointercancel={endPanDrag}
    onlostpointercapture={losePanDragCapture}
  >
    <div class="viewer-pan-surface" style={panSurfaceStyle}>
      <canvas
        bind:this={freezeCanvasElement}
        data-shows={frameLive ? (frameSharp ? 'requested' : 'placeholder') : 'previous'}
        class="viewer-image-freeze"
        class:visible={freezeVisible}
        class:leaving={frameLeaving}
        style={frameLive ? visualStyle : frozenStyle}
        aria-hidden="true"
      ></canvas>
      {#if renderedFile.viewer_support !== 'unsupported_media_type'}
      {#if renderedFile.media_kind === 'video'}
        <!-- svelte-ignore a11y_media_has_caption -->
        <video
          bind:this={videoElement}
          class="viewer-visual-media"
          class:viewer-image-concealed={freezeVisible && !frameLive}
          style={visualStyle}
          src={renderedFile.media_urls.content}
          preload="auto"
          autoplay
          loop
          onclick={(event) => { void togglePlayback(); restoreStageFocusAfterPointer(event); }}
          onloadedmetadata={syncVideoPresented}
          onloadeddata={syncVideoFrame}
          oncanplay={syncVideo}
          onerror={syncPlayableError}
          ontimeupdate={syncVideo}
          onplay={syncVideo}
          onpause={syncVideo}
          onended={syncVideo}
        ></video>
      {:else if renderedFile.media_kind === 'audio' || renderedFile.media_type.startsWith('audio/')}
        <div class="audio-stage viewer-audio-stage" style={`transform: rotate(${rotation}deg);`}>
          <div class="audio-art"><Icon name="audio" size={42} /></div>
          <audio bind:this={audioElement} src={renderedFile.media_urls.content} controls preload="auto" onvolumechange={(event) => setVolume(event.currentTarget.volume, event.currentTarget.muted)} onloadedmetadata={syncAudioPresented} onerror={syncPlayableError}></audio>
        </div>
      {:else if !textShown}
        <img
          bind:this={imageElement}
          class="viewer-visual-media"
          class:viewer-image-concealed={freezeVisible}
          style={visualStyle}
          src={imageHeld ? undefined : imageAddress}
          data-source={renderedImageSource}
          alt={renderedFile.name}
          draggable={false}
          onload={syncImage}
          onerror={syncImageError}
        />
      {/if}
      {/if}
    </div>
  </div>

  {#if editor}
    {@render editor()}
  {:else if textShown}
    {#key renderedFile.media_urls.content}
      <TextDocument bind:this={textDocument} file={renderedFile} onReady={syncTextPresented} onError={syncTextError} />
    {/key}
  {/if}

  {#if comicAvailable && !comicEntered}
    <div class="viewer-controls-frame" style={controlsFrameStyle}>
      <button class="comic-read-button" type="button" style={comicReadStyle} disabled={comicLoading} aria-label="Read comic" onclick={(event) => { onToggleComic?.(); restoreStageFocusAfterPointer(event); }}>
        <svg class="icon" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.55" aria-hidden="true">
          <path d="M4.2 3.8h7.1a2 2 0 0 1 2 2v10.4H6.2a2 2 0 0 1-2-2V3.8Z"/>
          <path d="M13.3 5.8h2.5v10.4h-7a2.6 2.6 0 0 0-2.6 0"/>
        </svg>
        <span>{comicLoading ? 'Loading comic…' : 'Read comic'}</span>
        <svg class="icon enter-arrow" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.55" aria-hidden="true">
          <path d="M4 10h11M11 6l4 4-4 4"/>
        </svg>
      </button>
      {#if comicError}<div class="comic-error-overlay" role="alert">{comicError}</div>{/if}
    </div>
  {/if}

  {#if renderedFile.media_kind === 'video' || comicEntered}
    <div class="viewer-controls-frame" style={controlsFrameStyle}>
      <!-- Pointer entry keeps transient controls visible; onfocusin is the keyboard/focus equivalent. -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="lightbox-video-controls" class:comic-controls={comicEntered} class:is-idle={playbackControlsIdle} onpointerenter={handleControlsPointerEnter} onfocusin={showPlaybackControls}>
        {#if comicEntered}
          <button class="video-play comic-exit" type="button" aria-label="Exit comic (Space)" onclick={(event) => { onToggleComic?.(); restoreStageFocusAfterPointer(event); }}>
            <Icon name="close" size={13} /><span>Space</span>
          </button>
          <span class="video-time">{comicPage + 1}</span>
          <button class="video-progress" type="button" aria-label="Seek comic page" onclick={seekComic}>
            <span style={`width: ${comicProgress}%`}></span>
          </button>
          <span class="video-time">{comicPages}</span>
        {:else}
          <button class="video-play" type="button" aria-label={videoPaused ? 'Play video' : 'Pause video'} onclick={(event) => { void togglePlayback(); restoreStageFocusAfterPointer(event); }}>
            <Icon name={videoPaused ? 'play' : 'pause'} size={14} />
          </button>
          <span class="video-time">{clock(videoTime)}</span>
          <button class="video-progress" type="button" aria-label="Seek video" onclick={seekVideo} onpointerdown={beginVideoSeek} onpointermove={dragVideoSeek} onpointerup={endVideoSeek} onpointercancel={endVideoSeek} onlostpointercapture={loseVideoSeekCapture}>
            <span style={`width: ${videoProgress}%`}></span>
          </button>
          <span class="video-time">{videoLength ? clock(videoLength) : (mediaDuration(renderedFile) || '0:00')}</span>
          {#if videoHasSound}<VolumeControl {volume} {silent} onToggle={toggleMute} onVolume={(next) => setVolume(next, false)} onPointerDone={restoreStageFocusAfterPointer} />{/if}
        {/if}
      </div>
    </div>
  {/if}

  {#if waitingForTarget}<div class="viewer-notice" role="status" aria-live="polite"><span class="viewer-notice-spinner" aria-hidden="true"></span>Loading…</div>{/if}
  {#if connectionLost}
    <div class="viewer-notice" role="alert">No connection to the server. Trying again… <button type="button" onclick={() => void retryMedia()}>Try now</button></div>
  {:else if mediaError}
    <div class="viewer-media-error" role="alert">{mediaError}</div>
  {:else if navigationError}
    <div class="viewer-notice" role="alert">Can't move to other files: {navigationError}</div>
  {/if}
  {#if modeFeedback}<div class="viewer-mode-feedback" role="status" aria-live="polite">{modeFeedback}</div>{/if}

  {#if !editor}
  <div class="viewer-mode-controls" aria-label="Viewer display controls">
    <button type="button" class="viewer-mode-button" class:active={fitMode === 'fit_window'} aria-label="Fit to window" title="Fit to window (1)" onclick={(event) => { setFitMode('fit_window', true); restoreStageFocusAfterPointer(event); }}>1</button>
    <button type="button" class="viewer-mode-button" aria-label="Cycle fit mode" title="Cycle fit mode (V)" onclick={(event) => { cycleFitMode(); restoreStageFocusAfterPointer(event); }}>V</button>
    <button type="button" class="viewer-mode-button" class:active={fitMode === 'actual'} aria-label="Actual size" title="Actual size (2)" onclick={(event) => { setFitMode('actual', true); restoreStageFocusAfterPointer(event); }}>2</button>
    <button type="button" class="viewer-mode-button" aria-label="Rotate left" title="Rotate left (L)" onclick={(event) => { rotateViewerAndReconcile('left'); restoreStageFocusAfterPointer(event); }}>↺</button>
    <button type="button" class="viewer-mode-button" aria-label="Rotate right" title="Rotate right (R)" onclick={(event) => { rotateViewerAndReconcile('right'); restoreStageFocusAfterPointer(event); }}>↻</button>
    <button type="button" class="viewer-mode-button" class:active={isFullscreen} aria-label="Toggle fullscreen" title="Fullscreen (F)" onclick={(event) => { void toggleFullscreen(); restoreStageFocusAfterPointer(event); }}>F</button>
  </div>

  <button class="lightbox-nav-arrow prev" class:near={nearArrow === 'prev'} type="button" title={`Previous ${navigationUnit} (←)`} aria-label={`Previous ${navigationUnit}`} onclick={(event) => { onPrev(); restoreStageFocusAfterPointer(event); }}><Icon name="chev_left" size={20} /></button>
  <button class="lightbox-nav-arrow next" class:near={nearArrow === 'next'} type="button" title={`Next ${navigationUnit} (→)`} aria-label={`Next ${navigationUnit}`} onclick={(event) => { onNext(); restoreStageFocusAfterPointer(event); }}><Icon name="chev_right" size={20} /></button>
  {/if}
</div>

<style>
  :global(.viewer-stage) {
    position: relative;
    overflow: hidden;
  }

  .viewer-pan-viewport {
    position: absolute;
    inset: 0;
    overflow: auto;
    scrollbar-width: none;
    overscroll-behavior: contain;
  }

  .viewer-pan-viewport::-webkit-scrollbar { display: none; }

  .viewer-pan-viewport.pannable {
    cursor: grab;
    touch-action: none;
  }

  .viewer-pan-viewport.pannable.dragging {
    cursor: grabbing;
    user-select: none;
  }

  :global(.viewer-stage:fullscreen.cursor-idle) .viewer-pan-viewport {
    cursor: none;
  }

  .viewer-pan-surface {
    position: relative;
    min-width: 100%;
    min-height: 100%;
  }

  :global(.viewer-stage:fullscreen) {
    width: 100vw;
    height: 100vh;
    background: #000;
  }

  :global(.viewer-stage:fullscreen.cursor-idle) {
    cursor: none;
  }

  :global(.viewer-stage .viewer-visual-media) {
    object-fit: contain;
    transition: filter 120ms ease, opacity 120ms ease;
  }

  :global(.viewer-stage.nearest-scaling img.viewer-visual-media),
  :global(.viewer-stage.nearest-scaling .viewer-image-freeze) {
    image-rendering: pixelated;
  }

  .viewer-image-freeze {
    display: none;
    pointer-events: none;
    z-index: 2;
  }

  .viewer-image-freeze.visible {
    display: block;
  }

  .viewer-image-freeze.leaving {
    opacity: 0;
    transition: opacity 150ms ease;
  }

  @media (prefers-reduced-motion: reduce) {
    .viewer-image-freeze.leaving {
      transition: none;
    }
  }

  :global(.viewer-stage .viewer-visual-media.viewer-image-concealed) {
    visibility: hidden;
  }

  :global(.viewer-stage .viewer-audio-stage) {
    transform-origin: center;
    transition: transform 120ms ease, filter 120ms ease, opacity 120ms ease;
  }

  :global(.viewer-stage.waiting .viewer-visual-media),
  :global(.viewer-stage.waiting .viewer-audio-stage) {
    filter: grayscale(1) brightness(0.65);
    opacity: 0.58;
  }

  /* Out of the way of the picture, which may show already. */
  .viewer-notice {
    position: absolute;
    z-index: 5;
    left: 50%;
    top: 12px;
    transform: translateX(-50%);
    display: flex;
    align-items: center;
    gap: 8px;
    max-width: calc(100% - 24px);
    padding: 7px 12px;
    border-radius: 999px;
    background: rgba(0, 0, 0, 0.76);
    color: #fff;
    font: 500 12px/1.3 var(--font-ui, inherit);
    pointer-events: none;
  }

  .viewer-notice button {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-decoration: underline;
    white-space: nowrap;
    cursor: pointer;
    pointer-events: auto;
  }

  /* The toolbar is at the top there. */
  @media (max-width: 900px) {
    .viewer-notice {
      top: auto;
      bottom: 12px;
      width: max-content;
    }
  }

  .viewer-notice-spinner {
    width: 10px;
    height: 10px;
    border: 1.5px solid rgba(255, 255, 255, 0.8);
    border-top-color: transparent;
    border-radius: 50%;
    animation: g-spin 0.9s linear infinite;
  }

  .viewer-media-error {
    position: absolute;
    z-index: 5;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    padding: 7px 10px;
    border-radius: 5px;
    background: rgba(0, 0, 0, 0.76);
    color: #fff;
    font: 600 11px/1.2 var(--font-mono);
    pointer-events: none;
  }

  .viewer-media-error {
    max-width: min(420px, calc(100% - 40px));
    text-align: center;
  }

  .viewer-mode-feedback {
    position: absolute;
    z-index: 5;
    left: 50%;
    bottom: 54px;
    transform: translateX(-50%);
    padding: 7px 10px;
    border: 1px solid rgba(255, 255, 255, 0.16);
    border-radius: 5px;
    background: rgba(0, 0, 0, 0.76);
    color: #fff;
    font: 600 11px/1.2 var(--font-mono);
    pointer-events: none;
  }

  .viewer-mode-controls {
    position: absolute;
    z-index: 4;
    top: 12px;
    left: 50%;
    transform: translateX(-50%);
    display: flex;
    gap: 4px;
    padding: 4px;
    border: 1px solid rgba(255, 255, 255, 0.15);
    border-radius: 6px;
    background: rgba(0, 0, 0, 0.68);
    backdrop-filter: blur(8px);
  }

  .viewer-mode-button {
    min-width: 28px;
    height: 28px;
    padding: 0 7px;
    border: 0;
    border-radius: 4px;
    background: transparent;
    color: rgba(255, 255, 255, 0.72);
    font: 600 12px/1 var(--font-mono);
    cursor: pointer;
  }

  .viewer-mode-button:hover,
  .viewer-mode-button.active {
    color: #fff;
    background: rgba(255, 255, 255, 0.15);
  }

  :global(.viewer-stage:fullscreen .viewer-mode-controls) {
    top: 8px;
  }
</style>