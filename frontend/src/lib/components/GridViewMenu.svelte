<script lang="ts">
  import { getContext } from 'svelte';
  import { ApiClient } from '$lib/api/client';
  import { authState } from '$lib/stores/auth';
  import { changedGridView, changeGridView, gridViewSettings, isGridViewChange, resetGridView, type GridView } from '$lib/stores/gridView';
  import { refreshRuntimeConfigKey, runtimeConfig, type RefreshRuntimeConfig } from '$lib/stores/runtimeConfig';
  import { errorMessage } from '$lib/utils/format';
  import { parseInteger } from '$lib/utils/settings';
  import Icon from './Icon.svelte';
  import Popover from './Popover.svelte';

  const refreshRuntimeConfig = getContext<RefreshRuntimeConfig | undefined>(refreshRuntimeConfigKey);
  let popover: Popover;
  let open = $state(false);
  let saving = $state(false);
  let error = $state('');
  // Names of settings whose default this user can change; null until known.
  let editable = $state<string[] | null>(null);
  const savable = $derived($changedGridView.filter((option) => editable?.includes(gridViewSettings[option])));
  const canSetDefault = $derived(Object.values(gridViewSettings).some((name) => editable?.includes(name)));
  const sessionOnly = $derived(editable !== null && (!canSetDefault || ($changedGridView.length > 0 && savable.length === 0)));

  const layouts = [['square', 'Square'], ['fit', 'Fit'], ['tile', 'Tile']] as const;
  const modes = [['infinite', 'Infinite'], ['paged', 'Paged']] as const;
  const switches = [['hoverPlayGifs', 'Play GIFs on hover'], ['hoverPlayVideos', 'Play videos on hover']] as const;

  async function opened() {
    error = '';
    try {
      const { settings } = await new ApiClient($authState.csrfToken).getSettings();
      editable = settings.filter((setting) => !setting.locked).map((setting) => setting.name);
    } catch {
      // Without access to the settings, changes stay in this session.
      editable = [];
    }
  }

  function changeNumber(input: HTMLInputElement, option: 'gridSize' | 'itemsPerPage') {
    const change: Partial<GridView> = { [option]: parseInteger(input.value) ?? undefined };
    if (isGridViewChange(change)) changeGridView(change);
    input.value = String($runtimeConfig[option]);
  }

  async function setDefault() {
    saving = true;
    error = '';
    try {
      await new ApiClient($authState.csrfToken).updateSettings(savable.map((option) => ({ name: gridViewSettings[option], value: $runtimeConfig[option] })));
      await refreshRuntimeConfig?.();
    } catch (cause) {
      error = errorMessage(cause);
    } finally {
      saving = false;
    }
  }
</script>

{#snippet number(option: 'gridSize' | 'itemsPerPage', label: string, unit: string)}
  <span class="setting-field" class:has-unit={unit}><input class="g-input" aria-label={label} inputmode="numeric" autocomplete="off" value={$runtimeConfig[option]}
    onkeydown={(event) => { if (event.key === 'Enter') changeNumber(event.currentTarget, option); }} onchange={(event) => changeNumber(event.currentTarget, option)} />{#if unit}<span>{unit}</span>{/if}</span>
{/snippet}

<button class="g-btn g-btn-sm" type="button" aria-haspopup="dialog" aria-expanded={open} onclick={(event) => popover.toggle(event.currentTarget)}><Icon name="eye" size={14} /> View</button>
<Popover bind:this={popover} bind:open role="dialog" label="View" width={330} padding="6px 14px 12px" onOpen={opened}>
  <div class="grid-view-row">
    <span>Layout</span>
    <div class="seg" role="group" aria-label="Layout">
      {#each layouts as [value, label] (value)}<button type="button" class:is-active={$runtimeConfig.gridType === value} aria-pressed={$runtimeConfig.gridType === value} onclick={() => changeGridView({ gridType: value })}>{label}</button>{/each}
    </div>
  </div>
  <div class="grid-view-row">
    <span>Thumbnail size</span>
    {@render number('gridSize', 'Thumbnail size', 'px')}
    <!-- Sizes above the slider's range can still be typed. -->
    <input type="range" aria-label="Thumbnail size slider" min="64" max="512" step="4" value={$runtimeConfig.gridSize} oninput={(event) => changeGridView({ gridSize: Number(event.currentTarget.value) })} />
  </div>
  <div class="grid-view-row">
    <span>Browsing</span>
    <div class="seg" role="group" aria-label="Browsing">
      {#each modes as [value, label] (value)}<button type="button" class:is-active={$runtimeConfig.paginationMode === value} aria-pressed={$runtimeConfig.paginationMode === value} onclick={() => changeGridView({ paginationMode: value })}>{label}</button>{/each}
    </div>
  </div>
  <div class="grid-view-row">
    <span>Files per page</span>
    {@render number('itemsPerPage', 'Files per page', '')}
  </div>
  {#each switches as [option, label] (option)}
    <div class="grid-view-row">
      <span>{label}</span>
      <button class="setting-switch" type="button" role="switch" aria-checked={$runtimeConfig[option]} aria-label={label} onclick={() => changeGridView({ [option]: !$runtimeConfig[option] })}><span></span></button>
    </div>
  {/each}
  <div class="grid-view-actions">
    {#if error}<p class="setting-error" role="alert">{error}</p>
    {:else if sessionOnly}<p>Changes last for this session.</p>{/if}
    <button class="g-btn g-btn-sm" type="button" disabled={!$changedGridView.length || saving} onclick={resetGridView}>Reset to default</button>
    {#if canSetDefault}<button class="g-btn g-btn-sm" type="button" disabled={!savable.length || saving} onclick={setDefault}>Set as default</button>{/if}
  </div>
</Popover>

<style>
  .grid-view-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 4px 12px;
    min-height: 44px;
    padding: 5px 0;
    font-size: 13px;
  }

  .grid-view-row input[type='range'] {
    flex: 1 0 100%;
    margin: 4px 0;
    accent-color: var(--accent);
  }

  .grid-view-row :global(.g-input) {
    width: 84px;
    padding-block: 5px;
    font-size: 13px;
  }

  .grid-view-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
    margin: 6px -14px 0;
    padding: 12px 14px 0;
    border-top: 1px solid var(--border);
  }

  .grid-view-actions p {
    flex: 1 0 100%;
    margin: 0;
    font-size: 12.5px;
  }

  .grid-view-actions p:not(.setting-error) {
    color: var(--text-3);
  }
</style>
