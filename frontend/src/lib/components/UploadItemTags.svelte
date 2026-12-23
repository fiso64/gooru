<script lang="ts">
  import { parseTags } from '$lib/utils/format';
  import { tagsWithin } from '$lib/utils/tagLines';
  import type { TagCandidate } from '$lib/utils/tagSuggestions';
  import Icon from './Icon.svelte';
  import TagAutocompleteInput from './TagAutocompleteInput.svelte';

  let { name, tags, draft, completionTags, stagedCandidates, onDraft, onCommit, onRemove } = $props<{
    name: string;
    tags: string[];
    draft: string;
    completionTags: TagCandidate[];
    stagedCandidates: TagCandidate[];
    onDraft: (value: string) => void;
    onCommit: (value: string) => void;
    onRemove: (tag: string) => void;
  }>();

  const maxLines = 3;
  const moreWidth = 74;
  let control: HTMLDivElement;
  let shown = $state({ leading: Infinity, trailing: 0 });
  // Rows are reused for other files, so these say which file they are about.
  let expandedFor = $state('');
  let added = $state<{ name: string; tags: string[] }>({ name: '', tags: [] });
  const expanded = $derived(expandedFor === name);
  const leftOut = $derived(Math.max(0, tags.length - shown.leading - shown.trailing));
  const afterLeftOut = $derived(shown.leading + leftOut);

  /** How many tags at the end were added here by hand. */
  function addedCount(): number {
    if (added.name !== name) return 0;
    const other = tags.findLastIndex((tag: string) => !added.tags.includes(tag));
    return tags.length - 1 - other;
  }

  function commit(value: string) {
    const before = added.name === name ? added.tags : [];
    added = { name, tags: [...before, ...parseTags(value).filter((tag) => !tags.includes(tag))] };
    onCommit(value);
  }

  function removeLast(tag: string) {
    // Not one that cannot be seen.
    if (!expanded && leftOut > 0 && shown.trailing === 0) expandedFor = name;
    else onRemove(tag);
  }

  function measure() {
    const input = control.querySelector<HTMLElement>('.tag-autocomplete');
    const style = getComputedStyle(control);
    shown = tagsWithin(maxLines, addedCount(), {
      // Tags left out stay in the document, out of the flow, to keep their width.
      tags: Array.from(control.querySelectorAll<HTMLElement>('.g-tag'), (tag) => tag.getBoundingClientRect().width),
      more: moreWidth,
      input: input?.getBoundingClientRect().width ?? 0,
      gap: parseFloat(style.columnGap) || 0,
      available: control.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)
    });
  }

  $effect(() => {
    void tags;
    // Once the effects of all rows have run, so that they share one page layout.
    let current = true;
    queueMicrotask(() => { if (current) measure(); });
    return () => { current = false; };
  });

  $effect(() => {
    let width = control.clientWidth;
    const observer = new ResizeObserver(() => {
      // It also reports the size it starts with, and heights, which do not matter.
      if (control.clientWidth === width) return;
      width = control.clientWidth;
      measure();
    });
    observer.observe(control);
    return () => observer.disconnect();
  });
</script>

{#snippet more()}
  <button class="upload-tags-more" type="button" style:width={`${moreWidth}px`} aria-expanded={expanded} aria-label={expanded ? `Show fewer tags of ${name}` : `Show ${leftOut} more tags of ${name}`} onclick={() => (expandedFor = expanded ? '' : name)}>{expanded ? 'Show less' : `+${leftOut} more`}</button>
{/snippet}

<div bind:this={control} class="upload-item-tags upload-tags-control" aria-label={`Tags for ${name}`}>
  {#each tags as tag, index}
    {@const separator = tag.indexOf(':')}
    {#if leftOut > 0 && index === afterLeftOut}{@render more()}{/if}
    <span class="g-tag" class:is-left-out={!expanded && index >= shown.leading && index < afterLeftOut} title={tag}>
      {#if separator > 0}
        <span class="g-tag-ns">{tag.slice(0, separator)}:</span><span class="upload-tag-value">{tag.slice(separator + 1)}</span>
      {:else}
        <span class="upload-tag-value">{tag}</span>
      {/if}
      <button class="g-tag-x" type="button" aria-label={`Remove ${tag} from ${name}`} onclick={() => onRemove(tag)}>
        <Icon name="close" size={11} />
      </button>
    </span>
  {/each}
  {#if leftOut > 0 && shown.trailing === 0}{@render more()}{/if}
  <TagAutocompleteInput
    value={draft}
    tags={completionTags}
    {stagedCandidates}
    existing={tags}
    placeholder="add tag"
    ariaLabel={`Add tag to ${name}`}
    onInput={onDraft}
    onCommit={commit}
    onRemoveLast={removeLast}
  />
</div>

<style>
  .upload-item-tags {
    position: relative;
    margin-top: 6px;
    min-height: 30px;
  }

  .g-tag,
  .upload-item-tags :global(.tag-autocomplete) {
    position: relative;
    z-index: 2;
  }

  .g-tag {
    max-width: min(100%, 220px);
  }

  .g-tag.is-left-out {
    position: absolute;
    top: 0;
    left: 0;
    visibility: hidden;
  }

  .upload-tag-value {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .upload-tags-more {
    position: relative;
    z-index: 2;
    padding: 3px 6px;
    text-align: left;
    border: 0;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: 11.5px;
    white-space: nowrap;
    cursor: pointer;
  }

  .upload-tags-more:hover {
    text-decoration: underline;
  }
</style>
