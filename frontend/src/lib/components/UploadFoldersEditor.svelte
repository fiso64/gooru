<script lang="ts">
  import type { UploadFolder } from '$lib/api/types';
  import { uploadFolderID } from '$lib/utils/settings';
  import Icon from './Icon.svelte';
  import TagListInput from './TagListInput.svelte';

  let { folders, fixed = false, disabled = false, onSave } = $props<{
    folders: UploadFolder[];
    /** Folders cannot be added, moved or removed. */
    fixed?: boolean;
    disabled?: boolean;
    onSave: (folders: UploadFolder[]) => Promise<boolean>;
  }>();

  type Draft = Omit<UploadFolder, 'default_tags'> & { default_tags: string[] };
  const strategies = [['queue', 'Queue'], ['reverse_queue', 'Reverse queue'], ['modtime', 'File modified']];
  // The folder being edited; a new one has no ID yet.
  let draft = $state<Draft | null>(null);
  let confirmingRemoval = $state(false);
  const original = $derived(folders.find((folder: UploadFolder) => folder.id === draft?.id));
  const moved = $derived(original && draft && draft.path.trim() !== original.path);

  function edit(folder?: UploadFolder) {
    confirmingRemoval = false;
    draft = folder
      ? { ...folder, default_tags: [...(folder.default_tags ?? [])] }
      : { id: '', name: '', path: '', added_at_strategy: 'queue', default_tags: [] };
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!draft) return;
    const saved = { ...$state.snapshot(draft), name: draft.name.trim(), path: draft.path.trim() };
    const next = saved.id
      ? folders.map((folder: UploadFolder) => (folder.id === saved.id ? saved : folder))
      : [...folders, { ...saved, id: uploadFolderID(saved.name, folders.map((folder: UploadFolder) => folder.id)) }];
    if (await onSave(next)) draft = null;
  }

  async function remove() {
    if (await onSave(folders.filter((folder: UploadFolder) => folder.id !== draft?.id))) draft = null;
  }
</script>

{#snippet form(value: Draft)}
  <form class="upload-folder-form" onsubmit={save}>
    <label class="field-row"><span>Name</span><input class="g-input" bind:value={value.name} required autocomplete="off" {disabled} /></label>
    {#if fixed}<div class="field-row"><span>Folder</span><code class="upload-folder-path">{value.path}</code></div>
    {:else}<label class="field-row"><span>Folder</span><input class="g-input settings-mono" bind:value={value.path} required placeholder="/path/on/the/server" autocomplete="off" spellcheck="false" {disabled} /></label>{/if}
    <div class="field-row"><span>Default tags</span>
      <TagListInput label="Add default tag" tags={value.default_tags} busy={disabled} onChange={(tags) => (value.default_tags = tags)} />
    </div>
    <div class="field-row"><span>Added time</span>
      <div><div class="seg" role="group" aria-label="Added time">
        {#each strategies as [strategy, label] (strategy)}<button type="button" class:is-active={value.added_at_strategy === strategy} aria-pressed={value.added_at_strategy === strategy} {disabled} onclick={() => (value.added_at_strategy = strategy)}>{label}</button>{/each}
      </div></div>
    </div>
    {#if confirmingRemoval}
      <div class="upload-folder-actions">
        <p>Its files stay on disk and in the library, but Gooru can no longer delete them.</p>
        <button class="g-btn g-btn-sm" type="button" {disabled} onclick={() => (confirmingRemoval = false)}>Keep</button>
        <button class="g-btn g-btn-sm settings-danger" type="button" {disabled} onclick={remove}>Remove folder</button>
      </div>
    {:else}
      <div class="upload-folder-actions">
        {#if value.id && !fixed}<button class="g-btn g-btn-sm g-btn-ghost" type="button" {disabled} onclick={() => (confirmingRemoval = true)}>Remove…</button>{/if}
        <p>{#if moved}Move the files yourself before restarting. Gooru only looks in the new place.{/if}</p>
        <button class="g-btn g-btn-sm" type="button" {disabled} onclick={() => (draft = null)}>Cancel</button>
        <button class="g-btn g-btn-sm g-btn-primary" type="submit" {disabled}>{value.id ? 'Save' : 'Add folder'}</button>
      </div>
    {/if}
  </form>
{/snippet}

<div class="upload-folders">
  {#each folders as folder (folder.id)}
    {#if draft && draft.id === folder.id}
      {@render form(draft)}
    {:else}
      <div class="upload-folder">
        <Icon name="folder" size={15} />
        <span class="upload-folder-name">{folder.name}</span>
        <span class="upload-folder-path">{folder.path}</span>
        <button class="g-btn g-btn-sm" type="button" aria-label={`Edit ${folder.name}`} {disabled} onclick={() => edit(folder)}>Edit</button>
      </div>
    {/if}
  {/each}
  {#if draft && !draft.id}
    {@render form(draft)}
  {:else if !fixed}
    <button class="g-btn g-btn-sm upload-folder-add" type="button" {disabled} onclick={() => edit()}><Icon name="plus" size={13} /> Add folder</button>
  {/if}
</div>
