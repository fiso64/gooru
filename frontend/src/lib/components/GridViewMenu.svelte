<script lang="ts">
  import { getContext } from 'svelte';
  import { ApiClient } from '$lib/api/client';
  import { authState } from '$lib/stores/auth';
  import { changedGridView, changeGridView, gridViewSettings, isGridViewChange, resetGridView, type GridView } from '$lib/stores/gridView';
  import { refreshRuntimeConfigKey, runtimeConfig, type RefreshRuntimeConfig } from '$lib/stores/runtimeConfig';
  import { errorMessage } from '$lib/utils/format';
  import { parseInteger } from '$lib/utils/settings';
  import Icon from './Icon.svelte';

  const refreshRuntimeConfig = getContext<RefreshRuntimeConfig | undefined>(refreshRuntimeConfigKey);
  let button: HTMLButtonElement;
  let popover: HTMLDivElement;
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

  function place() {
    const anchor = button.getBoundingClientRect();
    const left = Math.max(8, Math.min(anchor.right, window.innerWidth - 8) - popover.offsetWidth);
    popover.style.left = `${left}px`;
    popover.style.top = `${Math.max(8, Math.min(anchor.bottom + 6, window.innerHeight - popover.offsetHeight - 8))}px`;
  }

  async function toggled(event: ToggleEvent) {
    open = event.newState === 'open';
    if (!open) return;
    error = '';
    place();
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

<svelte:window onresize={() => { if (open) place(); }} />

{#snippet number(option: 'gridSize' | 'itemsPerPage', label: string, unit: string)}
  <span class="setting-field" class:has-unit={unit}><input class="g-input" aria-label={label} inputmode="numeric" autocomplete="off" value={$runtimeConfig[option]}
    onkeydown={(event) => { if (event.key === 'Enter') changeNumber(event.currentTarget, option); }} onchange={(event) => changeNumber(event.currentTarget, option)} />{#if unit}<span>{unit}</span>{/if}</span>
{/snippet}

<button bind:this={button} class="g-btn g-btn-sm" type="button" popovertarget="grid-view" aria-haspopup="dialog" aria-expanded={open}><Icon name="eye" size={14} /> View</button>
<!-- Keys pressed here must not reach the grid's shortcuts, which also stay off while any dialog is present. -->
<div bind:this={popover} id="grid-view" class="grid-view" popover="auto" role={open ? 'dialog' : undefined} aria-label="View" tabindex="-1" ontoggle={toggled} onkeydown={(event) => event.stopPropagation()}>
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
</div>

<style>
  .grid-view {
    position: fixed;
    inset: auto;
    width: min(330px, calc(100vw - 16px));
    max-height: calc(100vh - 16px);
    margin: 0;
    padding: 6px 14px 12px;
    overflow-y: auto;
    border: 1px solid var(--border-strong);
    border-radius: var(--r-3);
    background: var(--surface);
    color: var(--text);
    box-shadow: 0 10px 30px color-mix(in srgb, black 30%, transparent);
  }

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
