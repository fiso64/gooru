<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { heldURLImportID, type UploadItem } from '$lib/state/uploadItems';
  import { urlImportContentURL } from '$lib/api/urlImports';

  let { file, item } = $props<{ file?: File; item: UploadItem }>();
  let host = $state<HTMLDivElement | undefined>();
  let visible = $state(false);
  let previewURL = $state('');
  // Once shown, a picture from the server stays, so that scrolling does not fetch it again.
  let seen = $state(false);
  // Pasted links have no local file: the server has it, first as a download and
  // then in the library, where thumbnails are always images.
  const libraryThumbnail = $derived(item.urlImportID && item.remoteFileID ? `/api/v1/files/${encodeURIComponent(item.remoteFileID)}/thumbnail` : '');

  onMount(() => {
    const node = host;
    if (!node || typeof IntersectionObserver === 'undefined') {
      visible = seen = true;
      return;
    }
    const observer = new IntersectionObserver((entries) => {
      visible = entries.some((entry) => entry.isIntersecting);
      seen ||= visible;
    }, { rootMargin: '160px 0px' });
    observer.observe(node);
    return () => observer.disconnect();
  });

  $effect(() => {
    const source = file;
    const urlImportID = heldURLImportID(item);
    if (seen && (urlImportID || libraryThumbnail)) {
      previewURL = urlImportID ? urlImportContentURL(urlImportID) : libraryThumbnail;
      return;
    }
    if (!visible || !source || (!source.type.startsWith('image/') && !source.type.startsWith('video/'))) {
      previewURL = '';
      return;
    }
    const url = URL.createObjectURL(source);
    previewURL = url;
    return () => {
      URL.revokeObjectURL(url);
      if (previewURL === url) previewURL = '';
    };
  });

  function itemIcon() {
    if (item.type?.startsWith('video/')) return 'video';
    if (item.type?.startsWith('audio/')) return 'audio';
    if (item.type === 'image/gif') return 'gif';
    if (item.type?.startsWith('text/')) return 'text';
    if (item.name.match(/\.(zip|tar|gz)$/i)) return 'folder';
    return 'photo';
  }
</script>

<div bind:this={host} class="thumb-tile" data-upload-preview>
  {#if previewURL && item.type?.startsWith('video/') && !libraryThumbnail}
    <!-- svelte-ignore a11y_media_has_caption -->
    <video src={previewURL} muted playsinline preload="metadata"></video>
  {:else if previewURL && (item.type?.startsWith('image/') || libraryThumbnail)}
    <img src={previewURL} alt="" loading="lazy" decoding="async" />
  {:else}
    <Icon name={itemIcon()} size={18} />
  {/if}
</div>
