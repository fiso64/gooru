<script lang="ts">
  import type { CustomLink } from '$lib/api/types';
  import Icon from './Icon.svelte';

  let { links, disabled = false, onSave } = $props<{
    links: CustomLink[];
    disabled?: boolean;
    onSave: (links: CustomLink[]) => Promise<boolean>;
  }>();

  // The link being edited, and its place in the list; a new one goes at the end.
  let draft = $state<(CustomLink & { index: number }) | null>(null);

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!draft) return;
    const next = [...links];
    next[draft.index] = { name: draft.name.trim(), url: draft.url.trim() };
    if (await onSave(next)) draft = null;
  }

  async function remove() {
    if (await onSave(links.filter((_link: CustomLink, index: number) => index !== draft?.index))) draft = null;
  }
</script>

{#snippet form(value: CustomLink & { index: number })}
  <form class="upload-folder-form" onsubmit={save}>
    <label class="field-row"><span>Name</span><input class="g-input" bind:value={value.name} required autocomplete="off" {disabled} /></label>
    <label class="field-row"><span>Address</span><input class="g-input settings-mono" bind:value={value.url} required placeholder={'https://example.com/search?q={tag:artist}'} autocomplete="off" spellcheck="false" {disabled} /></label>
    <div class="upload-folder-actions">
      {#if value.index < links.length}<button class="g-btn g-btn-sm g-btn-ghost" type="button" {disabled} onclick={remove}>Remove</button>{/if}
      <p>Use <code>{'{name}'}</code>, <code>{'{tags}'}</code> or a tag's value, such as <code>{'{tag:artist}'}</code>.</p>
      <button class="g-btn g-btn-sm" type="button" {disabled} onclick={() => (draft = null)}>Cancel</button>
      <button class="g-btn g-btn-sm g-btn-primary" type="submit" {disabled}>{value.index < links.length ? 'Save' : 'Add link'}</button>
    </div>
  </form>
{/snippet}

<div class="upload-folders">
  {#each links as link, index (link.name)}
    {#if draft?.index === index}
      {@render form(draft)}
    {:else}
      <div class="upload-folder">
        <Icon name="external" size={15} />
        <span class="upload-folder-name">{link.name}</span>
        <span class="upload-folder-path">{link.url}</span>
        <button class="g-btn g-btn-sm" type="button" aria-label={`Edit ${link.name}`} {disabled} onclick={() => (draft = { ...link, index })}>Edit</button>
      </div>
    {/if}
  {/each}
  {#if draft && draft.index === links.length}
    {@render form(draft)}
  {:else}
    <button class="g-btn g-btn-sm upload-folder-add" type="button" {disabled} onclick={() => (draft = { name: '', url: '', index: links.length })}><Icon name="plus" size={13} /> Add link</button>
  {/if}
</div>
