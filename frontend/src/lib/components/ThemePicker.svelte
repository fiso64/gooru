<script lang="ts">
  import { choiceLabel } from '$lib/utils/settings';

  let { choices, value, disabled, onPick } = $props<{
    choices: string[];
    value: string;
    disabled: boolean;
    onPick: (theme: string) => void;
  }>();
</script>

<div class="theme-picker" role="group" aria-label="Theme">
  {#each choices as theme (theme)}
    <button type="button" data-theme-choice={theme} aria-pressed={value === theme} {disabled} onclick={() => onPick(theme)}>
      <span class="theme-preview" aria-hidden="true">
        <span class="theme-preview-bar"></span>
        <span class="theme-preview-side"><i></i><i></i><i></i></span>
        <span class="theme-preview-grid"><i></i><i></i><i></i><i></i><i></i><i></i></span>
      </span>
      {choiceLabel(theme)}
    </button>
  {/each}
</div>
