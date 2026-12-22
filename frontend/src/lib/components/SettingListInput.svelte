<script lang="ts">
  import Icon from './Icon.svelte';

  let { label, items, disabled = false, numeric = false, onChange } = $props<{
    label: string;
    items: string[];
    disabled?: boolean;
    numeric?: boolean;
    onChange: (items: string[]) => void;
  }>();
  let draft = $state('');

  function add() {
    const added = draft.split(/[\s,]+/).filter((item) => item && !items.includes(item));
    draft = '';
    if (added.length) onChange([...items, ...new Set(added)]);
  }
</script>

<div class="setting-list">
  {#each items as item (item)}
    <span class="g-tag setting-chip">
      {item}
      <button type="button" aria-label={`Remove ${item}`} {disabled} onclick={() => onChange(items.filter((other: string) => other !== item))}><Icon name="close" size={11} /></button>
    </span>
  {/each}
  <input
    class="g-input" aria-label={label} placeholder="Add…" autocomplete="off" spellcheck="false" {disabled}
    inputmode={numeric ? 'numeric' : undefined}
    bind:value={draft}
    onkeydown={(event) => { if (event.key === 'Enter') { event.preventDefault(); add(); } }}
    onblur={add}
  />
</div>
