<script lang="ts">
  import { onMount } from 'svelte';
  import { useQueryClient } from '@tanstack/svelte-query';
  import { ApiClient } from '$lib/api/client';
  import type { Setting, TagItem } from '$lib/api/types';
  import { createAllTagsQuery } from '$lib/queries/library';
  import { authState } from '$lib/stores/auth';
  import { isGridDirection, nextGridIndex } from '$lib/utils/gridNavigation';
  import { errorMessage } from '$lib/utils/format';
  import ActionDialog from './ActionDialog.svelte';
  import Icon from './Icon.svelte';
  import { matchesShortcut, matchesShortcutModifiers, isEditableShortcutTarget } from '$lib/utils/keyboard';

  let {
    libraryCount,
    onTag,
    onNamespace
  } = $props<{
    libraryCount: number;
    onTag: (tag: string) => void;
    onNamespace: (namespace: string) => void;
  }>();

  const allTagsQuery = createAllTagsQuery(
    () => Boolean($authState.user),
    () => $authState.user?.username ?? ''
  );
  const tags = $derived(allTagsQuery.data?.tags ?? []);
  const loading = $derived(allTagsQuery.isLoading);
  const error = $derived(allTagsQuery.isError ? errorMessage(allTagsQuery.error) : '');
  const completeLibraryCount = $derived(allTagsQuery.data?.library_count ?? libraryCount);

  const queryClient = useQueryClient();
  let hiddenSetting = $state<Setting>();
  const hiddenTags = $derived((hiddenSetting?.value ?? []) as string[]);
  let menu: HTMLDivElement;
  let menuTag = $state('');
  let menuOpen = $state(false);
  let hiding = $state(false);
  let hideError = $state('');
  let rename = $state<{ from: string; to: string; busy: boolean; error: string } | null>(null);

  onMount(loadHiddenTags);

  async function loadHiddenTags() {
    try {
      const { settings } = await new ApiClient().getSettings();
      hiddenSetting = settings.find((setting) => setting.name === 'ui.hidden_tags');
    } catch {
      // The tags are still browsable; hiding is just not offered.
      hiddenSetting = undefined;
    }
  }

  function toggleMenu(event: MouseEvent, tag: string) {
    const anchor = (event.currentTarget as HTMLElement).getBoundingClientRect();
    hideError = '';
    menuTag = tag;
    menu.showPopover();
    menu.style.left = `${Math.max(8, anchor.right - menu.offsetWidth)}px`;
    menu.style.top = `${anchor.bottom + menu.offsetHeight + 12 > window.innerHeight ? anchor.top - menu.offsetHeight - 4 : anchor.bottom + 4}px`;
    menu.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus();
  }

  async function refreshLibrary() {
    await Promise.all([queryClient.invalidateQueries({ queryKey: ['files'] }), queryClient.invalidateQueries({ queryKey: ['library'] })]);
  }

  async function toggleHidden() {
    if (hiding) return;
    hiding = true;
    const value = hiddenTags.includes(menuTag) ? hiddenTags.filter((tag) => tag !== menuTag) : [...hiddenTags, menuTag];
    try {
      const { settings } = await new ApiClient($authState.csrfToken).updateSettings([{ name: 'ui.hidden_tags', value }]);
      hiddenSetting = settings.find((setting) => setting.name === 'ui.hidden_tags');
      menu.hidePopover();
      void refreshLibrary();
    } catch (cause) {
      hideError = errorMessage(cause);
    } finally {
      hiding = false;
    }
  }

  function startRename() {
    menu.hidePopover();
    rename = { from: menuTag, to: menuTag, busy: false, error: '' };
  }

  async function submitRename() {
    if (!rename || rename.busy) return;
    const to = rename.to.trim();
    if (!to || to === rename.from) {
      rename.error = 'Enter a new name.';
      return;
    }
    rename.busy = true;
    rename.error = '';
    try {
      await new ApiClient($authState.csrfToken).renameTag(rename.from, to);
      rename = null;
      await Promise.all([refreshLibrary(), loadHiddenTags()]);
    } catch (cause) {
      if (rename) Object.assign(rename, { busy: false, error: errorMessage(cause) });
    }
  }

  let filter = $state('');
  let tagPage = $state<HTMLElement | undefined>();
  const preferredNamespaces = ['', 'rating', 'subject', 'location', 'people', 'color', 'year', 'collection', 'film', 'camera'];

  const grouped = $derived.by(() => {
    const needle = filter.trim().toLowerCase();
    const groups = new Map<string, TagItem[]>();
    for (const tag of tags) {
      if (needle && !tag.name.toLowerCase().includes(needle)) continue;
      const key = tag.namespace ?? '';
      const items = groups.get(key) ?? [];
      items.push(tag);
      groups.set(key, items);
    }

    const ordered = [
      ...preferredNamespaces.filter((namespace) => groups.has(namespace)),
      ...Array.from(groups.keys())
        .filter((namespace) => !preferredNamespaces.includes(namespace))
        .sort((a, b) => a.localeCompare(b))
    ];

    return ordered.map((namespace) => ({
      namespace,
      label: namespace || 'tags',
      tags: (groups.get(namespace) ?? []).sort((a, b) => (b.count ?? 0) - (a.count ?? 0) || a.name.localeCompare(b.name))
    }));
  });

  function focusFirstTag(event: KeyboardEvent) {
    if (event.defaultPrevented || !matchesShortcut(event, 'ArrowDown') || isEditableShortcutTarget(event.target)) return;
    if (document.activeElement instanceof HTMLElement && document.activeElement.classList.contains('tagscloud-item')) return;
    const first = tagPage?.querySelector<HTMLButtonElement>('.tagscloud-item:not(.skeleton)');
    if (!first) return;
    event.preventDefault();
    first.focus({ preventScroll: true });
    first.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }

  function handleGridKeydown(event: KeyboardEvent) {
    if (!matchesShortcutModifiers(event) || !isGridDirection(event.key) || !(event.target instanceof HTMLButtonElement) || !event.target.classList.contains('tagscloud-item')) return;
    const buttons = Array.from(tagPage?.querySelectorAll<HTMLButtonElement>('.tagscloud-item:not(.skeleton)') ?? []);
    const currentIndex = buttons.indexOf(event.target);
    if (currentIndex < 0) return;
    const nextIndex = nextGridIndex(buttons.map((button) => button.getBoundingClientRect()), currentIndex, event.key);
    if (nextIndex === currentIndex) return;
    event.preventDefault();
    buttons[nextIndex]?.focus({ preventScroll: true });
    buttons[nextIndex]?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }

  function handleTagPageKeydown(event: KeyboardEvent) {
    handleGridKeydown(event);
    focusFirstTag(event);
  }
</script>

<svelte:window onkeydown={handleTagPageKeydown} />

<main class="main">
  <div bind:this={tagPage} class="page">
    <div class="page-header">
      <div class="g-eyebrow g-eyebrow-accent">Tags</div>
      <h1>{tags.length.toLocaleString()} tags across {completeLibraryCount.toLocaleString()} files</h1>
    </div>

    <div class="tag-filter-sticky">
      <label class="sr-only" for="tag-filter">Filter tags</label>
      <input id="tag-filter" class="g-input" placeholder="Filter tags…" bind:value={filter} />
    </div>

    {#if loading}
      <div class="tagscloud">
        {#each Array.from({ length: 10 }) as _}
          <div class="tagscloud-item skeleton"><span>Loading</span><span class="count">--</span></div>
        {/each}
      </div>
    {:else if error}
      <div class="empty-row error-state">{error}</div>
    {:else if grouped.length}
      {#each grouped as group}
        <section>
          <div class="tag-ns-header">
            <h3>{group.label}</h3>
            <span class="count">{group.tags.length.toLocaleString()} {group.tags.length === 1 ? 'tag' : 'tags'}</span>
          </div>
          <div class="tagscloud">
            {#each group.tags as tag}
              {@const hidden = hiddenTags.includes(tag.name)}
              <div class="tag-tile" class:is-hidden={hidden} class:is-open={menuOpen && menuTag === tag.name}>
              <button class="tagscloud-item" type="button" onclick={() => onTag(tag.name)}>
                {#if hidden}<Icon name="eye_off" size={13} /><span class="sr-only">Hidden</span>{/if}
                <span class="tag-name">
                  {#if tag.namespace}<span class="ns">{tag.namespace}:</span>{tag.value}{:else}{tag.name}{/if}
                </span>
                <span class="count">{(tag.count ?? 0).toLocaleString()}</span>
              </button>
              <button class="tag-more" type="button" title="Rename or hide" aria-label={`Options for ${tag.name}`} aria-haspopup="menu" onclick={(event) => toggleMenu(event, tag.name)}><Icon name="more" size={14} /></button>
              </div>
            {/each}
          </div>
        </section>
      {/each}
    {:else if tags.length}
      <div class="empty-row">No tags match “{filter}”.</div>
    {:else}
      <div class="empty-row">No tags have been indexed yet.</div>
    {/if}
  </div>
</main>

<div bind:this={menu} class="tag-menu" popover="auto" role="menu" aria-label={`Options for ${menuTag}`} tabindex="-1" ontoggle={(event) => (menuOpen = event.newState === 'open')}>
  <button type="button" role="menuitem" onclick={startRename}>Rename…</button>
  {#if hiddenSetting}
    <button type="button" role="menuitem" disabled={hiding || Boolean(hiddenSetting.locked)} onclick={toggleHidden}>{hiddenTags.includes(menuTag) ? 'Show in library' : 'Hide from library'}</button>
    {#if hiddenSetting.locked}<p>Hidden tags are set in the config file.</p>{/if}
  {/if}
  {#if hideError}<p class="setting-error" role="alert">{hideError}</p>{/if}
</div>

{#if rename}
  <ActionDialog
    title="Rename tag"
    description={`Renames ${rename.from} on every file. Saved searches keep the old name.`}
    label="New name"
    value={rename.to}
    confirmText="Rename"
    busy={rename.busy}
    error={rename.error}
    onInput={(value) => { if (rename) rename.to = value; }}
    onCancel={() => (rename = null)}
    onConfirm={() => void submitRename()}
  />
{/if}

<style>
  .tag-tile {
    position: relative;
    min-width: 0;
  }

  .tag-tile .tagscloud-item {
    width: 100%;
  }

  .tag-tile .tag-name {
    flex: 1;
    text-align: left;
  }

  .tag-tile :global(.tagscloud-item > svg) {
    flex: none;
  }

  .tag-tile.is-hidden .tagscloud-item,
  .tag-tile.is-hidden .ns {
    color: var(--text-3);
  }

  /* The button takes the count's place while the tile is in use. */
  .tag-more {
    position: absolute;
    inset: 1px 1px 1px auto;
    display: grid;
    place-items: center;
    width: 34px;
    border: 0;
    border-radius: var(--r-3);
    background: var(--surface-2);
    color: var(--text-2);
    opacity: 0;
    cursor: pointer;
  }

  .tag-more:hover {
    color: var(--text);
  }

  .tag-tile:hover .tag-more,
  .tag-tile.is-open .tag-more,
  .tag-more:focus-visible {
    opacity: 1;
  }

  /* Without a pointer to hover with, the button gets its own space. */
  @media (hover: none) {
    .tag-tile .tagscloud-item {
      padding-right: 40px;
    }

    .tag-more {
      background: none;
      opacity: 1;
    }
  }

  .tag-menu {
    position: fixed;
    inset: auto;
    width: 190px;
    margin: 0;
    padding: 5px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r-3);
    background: var(--surface);
    color: var(--text);
    box-shadow: 0 10px 30px color-mix(in srgb, black 30%, transparent);
  }

  .tag-menu button {
    display: block;
    width: 100%;
    padding: 7px 9px;
    border: 0;
    border-radius: var(--r-2);
    background: none;
    font-size: 13px;
    text-align: left;
    cursor: pointer;
  }

  .tag-menu button:hover:not(:disabled),
  .tag-menu button:focus-visible {
    background: var(--surface-2);
  }

  .tag-menu button:disabled {
    color: var(--text-4);
    cursor: default;
  }

  .tag-menu p {
    margin: 2px 9px 6px;
    font-size: 12px;
  }

  .tag-menu p:not(.setting-error) {
    color: var(--text-3);
  }

  :global(.tagscloud-item:focus-visible) {
    outline: 2px dashed currentColor;
    outline-offset: 3px;
    box-shadow: 0 0 0 2px var(--panel), 0 0 0 4px currentColor;
  }
</style>
