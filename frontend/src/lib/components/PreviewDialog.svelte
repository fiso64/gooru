<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import ActionDialog from './ActionDialog.svelte';
  import ExternalLinksMenu from './ExternalLinksMenu.svelte';
  import Icon from './Icon.svelte';
  import ReplaceFileDialog from './ReplaceFileDialog.svelte';
  import TextEditor from './TextEditor.svelte';
  import ViewerBackdrop from './ViewerBackdrop.svelte';
  import ViewerExtension from './ViewerExtension.svelte';
  import ViewerSidebar from './ViewerSidebar.svelte';
  import ViewerStage from './ViewerStage.svelte';
  import { ApiClient } from '$lib/api/client';
  import { hasRuntimeCapability, runtimeCapability, runtimeConfig } from '$lib/stores/runtimeConfig';
  import { immersiveView } from '$lib/stores/immersiveView';
  import { readViewerSessionPreferences, updateViewerSessionPreferences } from '$lib/state/viewerSessionPreferences';
  import { canFindSimilar } from '$lib/utils/media';
  import { similarTo } from '$lib/search/tokens';
  import { keepTextDraft } from '$lib/state/textDrafts';
  import { maxEditableBytes } from '$lib/utils/editableText';
  import { comicPageAt, isComicFile, moveComicPage } from '$lib/utils/comic';
  import { errorMessage, formatBytes, mediaDimensions, mediaDuration } from '$lib/utils/format';
  import { claimFocus } from '$lib/utils/focus';
  import { matchesShortcut, matchesShortcutModifiers, isEditableShortcutTarget } from '$lib/utils/keyboard';
  import { hasBlockingModal } from '$lib/utils/modal';
  import { isEmptyViewerTagShortcut } from '$lib/utils/viewerTagKeyRouting';
  import { isTextMedia, canUseOriginalInViewer, viewerImageSource } from '$lib/utils/media';
  import { clearViewerPreloadCache, preloadViewerMediaSource, preparedViewerFrame, retainViewerPreloads, type ViewerPreloadOptions, type ViewerPreloadTarget } from '$lib/utils/viewerPreload';
  import type { ComicManifest, FileItem } from '$lib/api/types';

  let {
    file,
    preloadPrev,
    preloadNext,
    preloadAhead = [],
    moveDirection = 1,
    navigationError = '',
    tagDraft,
    tagBusy,
    tagError,
    tags,
    onClose,
    onPrev,
    onNext,
    onTagInput,
    onMutateTags,
    onRemoveTag,
    onTagSearch,
    onUntrack,
    onDelete,
    onContentReplaced,
    onNestedNavigationChange = () => undefined
  } = $props<{
    file: FileItem;
    preloadPrev?: FileItem;
    preloadNext?: FileItem;
    /** The files that follow in the direction of travel, nearest first. */
    preloadAhead?: FileItem[];
    moveDirection?: -1 | 1;
    navigationError?: string;
    tagDraft: string;
    tagBusy: boolean;
    tagError: string;
    tags: Array<{ name?: string; tag?: string; namespace?: string; value?: string; count?: number }>;
    onClose: () => void;
    onPrev: () => void | Promise<void>;
    onNext: () => void | Promise<void>;
    onTagInput: (fileID: string, value: string) => void;
    onMutateTags: (file: FileItem, operation: 'add' | 'set' | 'remove', value?: string) => void;
    onRemoveTag: (file: FileItem, tag: string) => void;
    onTagSearch: (tag: string) => void;
    onUntrack: (file: FileItem) => void;
    onDelete: (file: FileItem) => void;
    onContentReplaced: (file: FileItem) => void;
    onNestedNavigationChange?: (active: boolean) => void;
  }>();

  const initialViewerPreferences = readViewerSessionPreferences({
    preferOriginal: $runtimeConfig.loadFullMediaByDefault,
    rotation: 0,
    fitMode: 'fit_window',
    scaling: $runtimeConfig.viewerScaling,
    volume: 1,
    muted: false
  });

  let dialogElement = $state<HTMLDivElement | undefined>();
  let fullscreen = $state(false);
  const immersive = $derived($immersiveView.look !== 'off' && (!fullscreen || $immersiveView.fullscreen));
  const extended = $derived(immersive && $immersiveView.look !== 'blur_more');
  let extensionShown = $state(false);
  let pictureVersion = $state(0);
  let downloadLink = $state<HTMLAnchorElement | undefined>();
  let openOriginalLink = $state<HTMLAnchorElement | undefined>();
  let preferOriginal = $state(initialViewerPreferences.preferOriginal);
  let tagMode = $state<'add' | 'remove'>('add');
  let comicManifest = $state<ComicManifest | null>(null);
  let comicPageIndex = $state(0);
  let comicEntered = $state(false);
  let comicLoading = $state(false);
  let comicError = $state('');
  let comicController: AbortController | undefined;
  let navigationDirection: -1 | 1 = 1;
  let presentedSource = $state('');
  // The comic page that the background shows. It stays until the next page is there.
  let backdropPage = $state('');
  let primedNeighbors = '';
  let primeGeneration = 0;
  let stage = $state<ViewerStage | undefined>();
  let manifestRequest: { fileID: string; promise: Promise<ComicManifest> } | undefined;
  let replaceDialog = $state<ReplaceFileDialog | undefined>();
  let editing = $state(false);
  let unsavedText = $state(false);
  let leaveEditor = $state.raw<(() => void) | undefined>();


  const originalAvailable = $derived(canUseOriginalInViewer(file));
  const previewAvailable = $derived(hasRuntimeCapability($runtimeConfig, runtimeCapability.previewImages));
  const effectivePreferOriginal = $derived(!previewAvailable || preferOriginal);
  const comicAvailable = $derived(isComicFile(file));
  const editable = $derived(isTextMedia(file) && file.can_delete && file.size <= maxEditableBytes);
  const currentComicPage = $derived(comicPageAt(comicManifest, comicPageIndex));
  const imageSource = $derived(comicEntered && currentComicPage ? currentComicPage.url : viewerImageSource(file, effectivePreferOriginal));
  const sidebarMetadata = $derived.by(() => {
    const dimensionLabel = mediaDimensions(file);
    const pageLabel = file.metadata.page_count
      ? `${file.metadata.page_count} ${file.metadata.page_count === 1 ? 'page' : 'pages'} · `
      : dimensionLabel
        ? `${dimensionLabel} · `
        : '';
    const rows: Array<{ label: string; value: string; className?: string }> = [
      { label: 'Path', value: file.safe_display_path, className: 'path' },
      { label: 'Size', value: `${pageLabel}${formatBytes(file.size)}` }
    ];
    const duration = mediaDuration(file);
    if (duration) rows.push({ label: 'Length', value: duration });
    rows.push(
      { label: 'Added', value: modifiedLabel(file.added_at) },
      { label: 'Modified', value: modifiedLabel(file.modified_time) },
      { label: 'Mime', value: file.media_type },
      { label: 'Id', value: file.content_id, className: 'hash' }
    );
    return rows;
  });

  onMount(() => {
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : undefined;
    if ($runtimeConfig.fullscreenMediaByDefault) {
      const stage = dialogElement?.querySelector<HTMLElement>('.viewer-stage');
      if (stage) void stage.requestFullscreen().catch(() => undefined);
    }
    return claimFocus(dialogElement, previous);
  });

  $effect(() => {
    file.id;
    file.content_id;
    untrack(() => {
      comicController?.abort();
      comicController = undefined;
      manifestRequest = undefined;
      comicManifest = null;
      comicPageIndex = 0;
      comicEntered = false;
      backdropPage = '';
      comicLoading = false;
      comicError = '';
      tagMode = 'add';
      endEditing();
    });
  });

  // Speculative media belongs to an open viewer only.
  $effect(() => () => clearViewerPreloadCache());

  function isPlayable(target: FileItem) {
    return target.media_kind === 'video' || target.media_kind === 'audio' || target.media_type.startsWith('audio/');
  }

  // The source ViewerStage will actually render for this file: playable media
  // load the original, images follow the preview/original preference.
  function presentationSource(target: FileItem) {
    if (isTextMedia(target)) return '';
    return isPlayable(target) ? target.media_urls.content : viewerImageSource(target, effectivePreferOriginal);
  }

  function currentPreloadTarget(): ViewerPreloadTarget {
    return { fileID: file.id, source: comicEntered && currentComicPage ? currentComicPage.url : presentationSource(file) };
  }

  /** The still picture that the viewer shows until a file is ready. */
  function placeholderSource(target: FileItem) {
    if (!['photo', 'gif', 'video', 'comic'].includes(target.media_kind) || !target.media_urls.thumbnail) return '';
    const size = $runtimeConfig.thumbnailSizes[0];
    if (!size) return target.media_urls.thumbnail;
    // The address that the grid uses for small cards, so that it is often loaded already.
    return `${target.media_urls.thumbnail}${target.media_urls.thumbnail.includes('?') ? '&' : '?'}size=${size}`;
  }

  type Preload = { file: FileItem; source: string; options: ViewerPreloadOptions };

  function preloadsFor(target: FileItem, bytes: boolean): Preload[] {
    const frameBox = stage?.frameBox();
    const preloads: Preload[] = [];
    if (target.media_kind === 'video' && previewAvailable) preloads.push({ file: target, source: target.media_urls.preview, options: { still: true, frameBox } });
    const source = presentationSource(target);
    // Another video or song is only worth its size when it comes next.
    if (source && (bytes || !isPlayable(target))) preloads.push({ file: target, source, options: pictureOptions() });
    return preloads;
  }

  function pictureOptions(): ViewerPreloadOptions {
    return { frameBox: stage?.frameBox() };
  }

  const targetOf = (preload: Preload): ViewerPreloadTarget => ({ fileID: preload.file.id, source: preload.source });

  $effect(() => {
    // Any requested source change invalidates speculative work immediately (latest wins),
    // except work for the newly requested target itself: that is usually the neighbor
    // preload already in flight, and cancelling it would restart the same download.
    // Further neighbors are not primed until ViewerStage presents this exact target.
    file.id;
    imageSource;
    comicEntered;
    comicPageIndex;
    presentedSource = '';
    primedNeighbors = '';
    // Also keep what is already loading for the files or pages around. Nothing new
    // starts until presentation.
    untrack(() => {
      primeGeneration++;
      retainViewerPreloads(keptTargets());
    });
  });

  function filesAhead(): FileItem[] {
    // File steps come from the library workflow (keyboard navigation never passes
    // through stagePrev/stageNext); navigationDirection only tracks comic pages.
    const neighbor = moveDirection < 0 ? preloadPrev : preloadNext;
    const ahead: FileItem[] = preloadAhead.length ? preloadAhead : neighbor ? [neighbor] : [];
    return ahead.filter((candidate) => candidate.id !== file.id);
  }

  function pagesAhead(): Preload[] {
    const pages = comicEntered
      ? [comicPageIndex + navigationDirection, comicPageIndex + navigationDirection * 2]
      : [0];
    return pages.flatMap((index) => {
      const page = comicPageAt(comicManifest, index);
      return page ? [{ file, source: page.url, options: pictureOptions() }] : [];
    });
  }

  function keptTargets(): ViewerPreloadTarget[] {
    const current = currentPreloadTarget();
    const targets = [current, ...pagesAhead().map(targetOf)];
    const behind = moveDirection < 0 ? preloadNext : preloadPrev;
    const ahead = filesAhead();
    for (const neighbor of [file, behind, ...ahead]) {
      if (neighbor) targets.push({ fileID: neighbor.id, source: placeholderSource(neighbor) });
    }
    // The file behind is not among them: one that was skipped must not go on loading.
    for (const [index, neighbor] of [file, ...ahead.slice(0, 2)].entries()) {
      targets.push(...preloadsFor(neighbor, index === 1).map(targetOf));
    }
    return targets;
  }

  async function prime() {
    const generation = ++primeGeneration;
    const ahead = filesAhead();
    retainViewerPreloads(keptTargets());
    const queue = comicEntered ? pagesAhead() : [...(ahead[0] ? preloadsFor(ahead[0], true) : []), ...pagesAhead(), ...(ahead[1] ? preloadsFor(ahead[1], false) : [])];
    // One after the other: what comes next gets the whole connection.
    for (const preload of queue) {
      await preloadViewerMediaSource(preload.file, preload.source, preload.options).catch(() => undefined);
      if (generation !== primeGeneration) return;
    }
  }

  // Stills are small. They come before anything else, so that quick steps and slow
  // connections have something to show.
  $effect(() => {
    if (comicEntered) return;
    for (const neighbor of filesAhead()) {
      const source = placeholderSource(neighbor);
      if (source) void untrack(() => preloadViewerMediaSource(neighbor, source, { still: true, frameBox: stage?.frameBox() })).catch(() => undefined);
    }
  });

  // On a cold viewer open the server can resolve the neighbor after the media
  // is already visible. Prime it then as well, without waiting for a second
  // presentation event. Do not repeatedly cancel an unchanged completed preload.
  $effect(() => {
    const source = presentedSource;
    const wanted = [...filesAhead().map((neighbor) => neighbor.id), comicManifest ? 'pages' : ''].join('|');
    if (!source || source !== imageSource || wanted === primedNeighbors) return;
    primedNeighbors = wanted;
    untrack(() => void prime());
  });

  function primeAfterPresentation(source: string) {
    if (source !== imageSource) return;
    presentedSource = source;
    if (comicEntered && preparedViewerFrame(file.id, source)) backdropPage = source;
    // Reading a comic starts with its list of pages.
    if (comicAvailable && !comicManifest) {
      const fileID = file.id;
      void loadComicManifest().then((manifest) => { if (file.id === fileID) comicManifest = manifest; }).catch(() => undefined);
    }
  }

  function loadComicManifest() {
    if (manifestRequest && manifestRequest.fileID === file.id) return manifestRequest.promise;
    comicController?.abort();
    const controller = new AbortController();
    comicController = controller;
    const promise = new ApiClient().getComicManifest(file.id, controller.signal);
    manifestRequest = { fileID: file.id, promise };
    // A failed attempt must not stand in the way of the next one.
    promise.catch(() => { if (manifestRequest?.promise === promise) manifestRequest = undefined; });
    return promise;
  }

  function focusTagInput(mode: 'add' | 'remove' = 'add') {
    tagMode = mode;
    document.getElementById(`tags-${file.id}`)?.focus();
  }

  function startEditing() {
    if (!editable || editing) return;
    editing = true;
    // Arrow keys belong to the text now.
    onNestedNavigationChange(true);
  }

  function endEditing() {
    editing = false;
    unsavedText = false;
    leaveEditor = undefined;
    onNestedNavigationChange(false);
  }

  /** Asks first if that would lose changes to the text. */
  function leaving(action: () => void) {
    if (editing && unsavedText) {
      leaveEditor = action;
      return;
    }
    if (editing) endEditing();
    return action();
  }

  function discardText() {
    const action = leaveEditor;
    keepTextDraft(file, undefined);
    endEditing();
    action?.();
  }

  function toggleViewerFullscreen() {
    // Reuse ViewerStage's existing fullscreen button so the rail action follows the same
    // enter/exit behavior and fullscreen-by-default close guard as the F shortcut/control.
    dialogElement
      ?.querySelector<HTMLButtonElement>('.viewer-stage .viewer-mode-button[aria-label="Toggle fullscreen"]')
      ?.click();
  }

  function toggleOriginalMedia() {
    if (!previewAvailable || !originalAvailable) return;
    preferOriginal = !preferOriginal;
    updateViewerSessionPreferences({ preferOriginal });
  }

  function handleViewerKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || hasBlockingModal() || !(matchesShortcutModifiers(event) || matchesShortcutModifiers(event, { shift: true }))) return;
    const viewerTagShortcut = isEmptyViewerTagShortcut(event, file.id);
    if (
      (matchesShortcut(event, 'ArrowLeft') || matchesShortcut(event, 'ArrowRight'))
      && viewerTagShortcut
      && event.target instanceof HTMLInputElement
    ) {
      event.preventDefault();
      event.stopPropagation();
      event.target.blur();
      // Navigation can await a server-side window lookup. Focus the new file's
      // tag input only after the selected file has actually changed.
      const navigation = event.key === 'ArrowLeft' ? stagePrev() : stageNext();
      void Promise.resolve(navigation).then(() => tick()).then(() => focusTagInput()).catch(() => undefined);
      return;
    }

    if (isEditableShortcutTarget(event.target) && !viewerTagShortcut) return;
    if (!matchesShortcutModifiers(event) && !matchesShortcut(event, 'Delete', { shift: true })) return;
    const key = event.key.toLowerCase();
    if (key === 't' || key === 'u') {
      event.preventDefault();
      event.stopPropagation();
      focusTagInput(key === 'u' ? 'remove' : 'add');
      return;
    }
    if (key === 'q' && previewAvailable && originalAvailable) {
      event.preventDefault();
      event.stopPropagation();
      toggleOriginalMedia();
      return;
    }
    if (key === 'e' && editable) {
      event.preventDefault();
      event.stopPropagation();
      startEditing();
      return;
    }
    if (key === 'd') {
      event.preventDefault();
      event.stopPropagation();
      downloadLink?.click();
      return;
    }
    if (key === 'o') {
      event.preventDefault();
      event.stopPropagation();
      openOriginalLink?.click();
      return;
    }
    if (matchesShortcut(event, 'Delete') || matchesShortcut(event, 'Delete', { shift: true })) {
      event.preventDefault();
      event.stopPropagation();
      if (event.shiftKey) {
        if (file.can_delete) onDelete(file);
      } else {
        onUntrack(file);
      }
    }
  }

  async function toggleComic() {
    if (!comicAvailable || comicLoading) return;
    if (comicEntered) {
      comicEntered = false;
      onNestedNavigationChange(false);
      return;
    }

    if (!comicManifest) {
      comicLoading = true;
      comicError = '';
      const fileID = file.id;
      try {
        const manifest = await loadComicManifest();
        if (file.id !== fileID) return;
        comicManifest = manifest;
      } catch (error) {
        if (file.id === fileID) comicError = errorMessage(error);
        return;
      } finally {
        if (file.id === fileID) comicLoading = false;
      }
    }

    if (!comicManifest?.pages.length) {
      comicError = 'This comic has no readable image pages.';
      return;
    }
    comicPageIndex = 0;
    comicEntered = true;
    onNestedNavigationChange(true);
  }

  function movePage(delta: number) {
    const next = moveComicPage(comicPageIndex, delta, comicManifest?.pages.length ?? 0);
    if (next !== comicPageIndex) {
      navigationDirection = delta < 0 ? -1 : 1;
      comicPageIndex = next;
    }
  }

  function stagePrev() {
    navigationDirection = -1;
    if (comicEntered) movePage(-1);
    else return leaving(onPrev);
  }

  function stageNext() {
    navigationDirection = 1;
    if (comicEntered) movePage(1);
    else return leaving(onNext);
  }

  function handleBackdropKeydown(event: KeyboardEvent) {
    if (event.target !== event.currentTarget || !matchesShortcut(event, 'Escape')) return;
    event.preventDefault();
    event.stopPropagation();
    leaving(onClose);
  }

  function modifiedLabel(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString('en-GB', { year: 'numeric', month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit' });
  }
</script>

<svelte:window onkeydown={handleViewerKeydown} />

<div
  bind:this={dialogElement}
  class="lightbox"
  class:immersive={immersive}
  class:extendable={extended}
  class:extended={extended && extensionShown}
  role="dialog"
  aria-modal="true"
  aria-labelledby="preview-title"
  tabindex="-1"
  onclick={(event) => { if (event.target === event.currentTarget) leaving(onClose); }}
  onkeydown={handleBackdropKeydown}
>
  {#snippet surroundings(inStage: boolean)}
    <ViewerBackdrop {file} source={(comicEntered && backdropPage) || placeholderSource(file)} />
    {#if extended && inStage === fullscreen}<ViewerExtension picture={() => stage?.shownPicture()} version={pictureVersion} look={$immersiveView.look === 'blur' ? 'blur' : 'extend'} black={fullscreen} bind:shown={extensionShown} />{/if}
  {/snippet}
  {#snippet backdrop()}{@render surroundings(true)}{/snippet}
  {#if $immersiveView.look !== 'off'}{@render surroundings(false)}{/if}

  <ViewerSidebar
    titleID="preview-title"
    eyebrow={file.media_kind}
    fileID={file.id}
    fileName={file.name}
    metadata={sidebarMetadata}
    tagValues={file.tags}
    tagCandidates={tags}
    {tagDraft}
    {tagBusy}
    {tagError}
    {tagMode}
    onClose={() => leaving(onClose)}
    onTagInput={(value) => onTagInput(file.id, value)}
    onCommitTag={(value) => onMutateTags(file, tagMode, value)}
    onRemoveTag={(tag) => onRemoveTag(file, tag)}
    onModeToggle={() => focusTagInput(tagMode === 'add' ? 'remove' : 'add')}
    onTagSearch={(tag) => leaving(() => onTagSearch(tag))}
  />

  <ViewerStage
    bind:this={stage}
    {file}
    {imageSource}
    placeholderSource={comicEntered ? '' : placeholderSource(file)}
    initialFitMode={$runtimeConfig.viewerFitMode}
    boundActualSizeToFit={$runtimeConfig.viewerActualSizeFitCap}
    initialScaling={$runtimeConfig.viewerScaling}
    onPrev={stagePrev}
    onNext={stageNext}
    onPrimaryAction={comicAvailable ? () => void toggleComic() : undefined}
    keyboardNavigation={comicEntered}
    navigationUnit={comicEntered ? 'page' : 'file'}
    closeOnFullscreenExit={$runtimeConfig.fullscreenMediaByDefault}
    onFullscreenExit={() => leaving(onClose)}
    {comicAvailable}
    {comicEntered}
    {comicLoading}
    comicPage={comicPageIndex}
    comicPages={comicManifest?.pages.length ?? 0}
    {comicError}
    {navigationError}
    onToggleComic={() => void toggleComic()}
    onComicPageSelect={(index) => {
      navigationDirection = index < comicPageIndex ? -1 : 1;
      comicPageIndex = index;
    }}
    onPresented={primeAfterPresentation}
    editor={editing ? textEditor : undefined}
    backdrop={immersive ? backdrop : undefined}
    bind:isFullscreen={fullscreen}
    onPictureChange={() => (pictureVersion += 1)}
  />

  <aside class="lightbox-rail">
    <button class="g-btn g-btn-ghost" type="button" title="Fullscreen (F)" aria-label="Toggle fullscreen" onclick={toggleViewerFullscreen}>
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M8 3H3v5M16 3h5v5M8 21H3v-5M16 21h5v-5" />
      </svg>
    </button>
    {#if previewAvailable && originalAvailable}
      <button
        class="g-btn g-btn-ghost"
        type="button"
        aria-label={preferOriginal ? 'Use derived preview' : 'Use original media'}
        aria-pressed={preferOriginal}
        title={preferOriginal ? 'Use derived preview (Q)' : 'Use original media (Q)'}
        onclick={toggleOriginalMedia}
      >
        <Icon name="photo" size={16} active={preferOriginal} />
      </button>
    {/if}
    <a bind:this={downloadLink} class="g-btn g-btn-ghost" href={file.media_urls.download || file.media_urls.content} title="Download original (D)" aria-label={`Download ${file.name}`}>
      <Icon name="download" size={16} />
    </a>
    <a bind:this={openOriginalLink} class="g-btn g-btn-ghost" href={file.media_urls.content} target="_blank" rel="noreferrer" title="Open original in new tab (O)" aria-label={`Open original ${file.name}`}>
      <Icon name="external" size={16} />
    </a>
    {#if hasRuntimeCapability($runtimeConfig, runtimeCapability.smartSearch) && canFindSimilar(file)}
      <button class="g-btn g-btn-ghost" type="button" title="Find similar" aria-label="Find similar" onclick={() => leaving(() => onTagSearch(similarTo(file.id)))}><Icon name="similar" size={16} /></button>
    {/if}
    <ExternalLinksMenu {file} comicPage={comicEntered ? comicPageIndex : undefined} />
    {#if editable}
      <button class="g-btn g-btn-ghost" type="button" title="Edit text (E)" aria-label={`Edit ${file.name}`} aria-pressed={editing} onclick={() => (editing ? leaving(() => undefined) : startEditing())}><Icon name="pencil" size={16} /></button>
    {/if}
    {#if file.can_delete && !editing}
      <button class="g-btn g-btn-ghost" type="button" title="Replace file" aria-label={`Replace ${file.name}`} onclick={() => replaceDialog?.start()}><Icon name="upload" size={16} /></button>
    {/if}
    <div class="rail-spacer"></div>
    <button class="g-btn g-btn-ghost" type="button" disabled title="Additional info coming soon" aria-label="Info"><Icon name="info" size={16} /></button>
    {#if file.can_delete}
      <button class="g-btn g-btn-ghost" type="button" title="Delete file from disk (Shift+Delete)" aria-label={`Delete ${file.name} from disk`} onclick={() => onDelete(file)}><Icon name="trash" size={16} /></button>
    {/if}
    <button class="g-btn g-btn-ghost" type="button" title="Remove from library without deleting the file (Delete)" aria-label={`Untrack ${file.name} from library`} onclick={() => onUntrack(file)}><Icon name="close" size={16} /></button>
  </aside>
</div>

{#if file.can_delete}
  <ReplaceFileDialog bind:this={replaceDialog} {file} onReplaced={onContentReplaced} />
{/if}

{#snippet textEditor()}
  <TextEditor
    {file}
    bind:dirty={unsavedText}
    onCancel={() => leaving(() => undefined)}
    onSaved={(saved) => {
      endEditing();
      onContentReplaced(saved);
    }}
  />
{/snippet}

{#if leaveEditor}
  <ActionDialog
    title="Discard changes?"
    description={`Your changes to "${file.name}" have not been saved.`}
    confirmText="Discard"
    destructive
    input={false}
    onCancel={() => (leaveEditor = undefined)}
    onConfirm={discardText}
  />
{/if}

<style>
  :global(.lightbox-rail .g-btn[aria-pressed='true']) {
    color: var(--accent);
    background: var(--accent-soft);
    border-color: var(--accent-line);
  }
</style>
