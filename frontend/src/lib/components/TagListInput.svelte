<script lang="ts">
  import { parseTags } from '$lib/utils/format';
  import type { TagCandidate } from '$lib/utils/tagSuggestions';
  import Icon from './Icon.svelte';
  import TagAutocompleteInput from './TagAutocompleteInput.svelte';

  // The field for a list of tags: the tags as chips, and an input with completions.
  let {
    label,
    tags,
    draft = $bindable(''),
    candidates = [],
    stagedCandidates = [],
    placeholder = 'add tag',
    busy = false,
    namespaces = false,
    onChange
  } = $props<{
    label: string;
    tags: string[];
    /** Text that is not a tag of the list yet. */
    draft?: string;
    candidates?: TagCandidate[];
    stagedCandidates?: TagCandidate[];
    placeholder?: string;
    busy?: boolean;
    /** The list holds namespaces instead of tags. */
    namespaces?: boolean;
    onChange: (tags: string[]) => void;
  }>();

  function commit(value: string) {
    draft = '';
    onChange(Array.from(new Set([...tags, ...parseTags(value)])));
  }

  function remove(tag: string) {
    onChange(tags.filter((other: string) => other !== tag));
  }
</script>

<div class="upload-tags-control">
  {#each tags as tag (tag)}
    {@const separator = tag.indexOf(':')}
    <span class="g-tag">
      {#if separator > 0}
        <span class="g-tag-ns">{tag.slice(0, separator)}:</span><span>{tag.slice(separator + 1)}</span>
      {:else}
        <span>{tag}</span>
      {/if}
      <button class="g-tag-x" type="button" disabled={busy} aria-label={`Remove ${tag}`} onclick={() => remove(tag)}>
        <Icon name="close" size={11} />
      </button>
    </span>
  {/each}
  <TagAutocompleteInput
    value={draft}
    tags={candidates}
    {stagedCandidates}
    existing={tags}
    {placeholder}
    readOnly={busy}
    {namespaces}
    ariaLabel={label}
    onInput={(value) => (draft = value)}
    onCommit={commit}
    onRemoveLast={remove}
  />
</div>
