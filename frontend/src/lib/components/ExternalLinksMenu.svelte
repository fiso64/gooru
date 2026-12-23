<script lang="ts">
  import type { FileItem } from '$lib/api/types';
  import { createExternalLinksQuery } from '$lib/queries/externalLinks';
  import { authState } from '$lib/stores/auth';
  import { fillCustomLink } from '$lib/utils/externalLinks';
  import { isTextMedia } from '$lib/utils/media';
  import Icon from './Icon.svelte';
  import PopupMenu from './PopupMenu.svelte';

  let { file, comicPage } = $props<{
    file: FileItem;
    /** Index of the comic page that is open. */
    comicPage?: number;
  }>();

  const query = createExternalLinksQuery(() => $authState.user?.username ?? '');
  const engines = $derived(file.media_kind === 'audio' || isTextMedia(file) ? [] : query.data?.search_engines ?? []);
  const links = $derived((query.data?.custom_links ?? []).flatMap((link) => {
    const url = fillCustomLink(link.url, file);
    return url ? [{ name: link.name, url }] : [];
  }));
  let menu: PopupMenu;
  let open = $state(false);
</script>

{#if engines.length || links.length}
  <button class="g-btn g-btn-ghost" type="button" title="Search elsewhere" aria-label="Search elsewhere" aria-haspopup="menu" aria-expanded={open} onclick={(event) => menu.toggle(event.currentTarget)}>
    <Icon name="search" size={16} />
  </button>
{/if}
<PopupMenu bind:this={menu} bind:open label="Search elsewhere" side="left">
  {#if engines.length}
    <p>Search with this {comicPage === undefined ? 'picture' : 'page'}</p>
    {#each engines as engine (engine.id)}
      <a role="menuitem" href={`/api/v1/files/${encodeURIComponent(file.id)}/search/${engine.id}${comicPage === undefined ? '' : `?page=${comicPage}`}`} target="_blank" rel="noopener" onclick={() => menu.hide()}>{engine.name}</a>
    {/each}
  {/if}
  {#if links.length}
    <p>Links</p>
    {#each links as link (link.name)}
      <a role="menuitem" href={link.url} target="_blank" rel="noopener noreferrer" onclick={() => menu.hide()}>{link.name}</a>
    {/each}
  {/if}
</PopupMenu>
