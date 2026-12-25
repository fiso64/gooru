<script lang="ts">
  import type { CustomLink, Setting, UploadFolder } from '$lib/api/types';
  import { bytesToMebibytes, choiceLabel, mebibytesToBytes, parseInteger, readableSetting, sameFolders } from '$lib/utils/settings';
  import CustomLinksEditor from './CustomLinksEditor.svelte';
  import SettingListInput from './SettingListInput.svelte';
  import SmartSearchStatus from './SmartSearchStatus.svelte';
  import TagListInput from './TagListInput.svelte';
  import ThemePicker from './ThemePicker.svelte';
  import UploadFoldersEditor from './UploadFoldersEditor.svelte';

  let { setting, busy, error, onStore, onReset, onError } = $props<{
    setting: Setting;
    busy: boolean;
    error: string;
    onStore: (value: unknown) => Promise<boolean>;
    onReset: () => void;
    onError: (message: string) => void;
  }>();

  const id = $derived(`setting-${setting.name}`);
  const list = $derived(Array.isArray(setting.value) ? setting.value.map(String) : []);
  const accents = ['#f4d976', '#a3e635', '#fb7185', '#7dd3fc', '#e5e7eb'];
  const sliders = ['ui.grid_size', 'media.preview_jpeg_quality'];
  const lockReasons: Record<string, string> = {
    configured: 'Set in the config file.',
    encryption: 'Only the config file can change this while encryption is on.'
  };
  const numeric = $derived(setting.type === 'int' || setting.type === 'bytes');
  const wide = $derived((setting.type === 'upload_targets' || setting.type === 'links') && !setting.locked);
  // Folders, links and sets of choices are too long for a button.
  const resetLabel = $derived(wide || setting.type === 'choices' ? 'Reset' : `Reset to ${readableSetting(setting, setting.fallback)}`);
  const canReset = $derived(setting.stored && (setting.type !== 'bool' || setting.value !== setting.fallback) && setting.locked !== 'policy' && setting.locked !== 'encryption'
    && !(setting.folders_locked && !sameFolders(setting.value as UploadFolder[], setting.fallback as UploadFolder[])));
  // Follows the slider while it is dragged; the value is stored on release.
  let sliding = $state<string | null>(null);

  function shown(): string {
    return setting.type === 'bytes' ? bytesToMebibytes(Number(setting.value)) : String(setting.value ?? '');
  }

  async function storeText(input: HTMLInputElement) {
    if (input.value === shown()) return onError('');
    let value: unknown = input.value.trim();
    if (setting.type === 'int') value = parseInteger(input.value);
    if (setting.type === 'bytes') value = mebibytesToBytes(input.value);
    if (value === null) return onError(setting.type === 'int' ? 'Enter a whole number.' : 'Enter a number.');
    // A refused value stays in the field for correcting.
    if (await onStore(value)) input.value = shown();
  }

  async function storeSlider(input: HTMLInputElement) {
    if (!await onStore(Number(input.value))) input.value = shown();
    sliding = null;
  }

  function storeList(items: string[]) {
    if (setting.type !== 'ints') return void onStore(items);
    const numbers = items.map(parseInteger);
    if (numbers.includes(null)) return onError('Enter whole numbers.');
    void onStore(numbers);
  }
</script>

<div class="setting-row" class:is-wide={wide} data-setting={setting.name}>
  <div class="setting-about">
    <div class="setting-title" title={setting.name}>
      {#if numeric && !setting.locked}<label for={id}>{setting.label}</label>{:else}<span>{setting.label}</span>{/if}
      {#if canReset}<button class="setting-reset" type="button" disabled={busy} onclick={onReset}>{resetLabel}</button>{/if}
    </div>
    {#if setting.description}<p>{setting.description}</p>{/if}
    {#if setting.locked && lockReasons[setting.locked]}<p>{lockReasons[setting.locked]}</p>{/if}
    {#if setting.folders_locked}<p>While encryption is on, only the config file can add, move or remove folders.</p>{/if}
    {#if setting.name === 'smart_search.enabled'}<SmartSearchStatus />{/if}
    {#if setting.restart_required}<p class="setting-pending" role="status">Restart Gooru to apply.</p>{/if}
    {#if error}<p class="setting-error" role="alert">{error}</p>{/if}
  </div>
  <div class="setting-control">
    {#if setting.locked}
      <span class="setting-value">{readableSetting(setting, setting.value)}</span>
    {:else if setting.type === 'bool'}
      <button class="setting-switch" type="button" role="switch" aria-checked={setting.value === true} aria-label={setting.label} disabled={busy} onclick={() => onStore(setting.value !== true)}><span></span></button>
    {:else if setting.name === 'ui.theme'}
      <ThemePicker choices={setting.choices ?? []} value={String(setting.value)} disabled={busy} onPick={onStore} />
    {:else if setting.type === 'choice'}
      <div class="seg" role="group" aria-label={setting.label}>
        {#if setting.value === ''}<button type="button" class="is-active" aria-pressed="true">Theme default</button>{/if}
        {#each setting.choices ?? [] as choice (choice)}
          <button type="button" class:is-active={setting.value === choice} aria-pressed={setting.value === choice} disabled={busy} onclick={() => { if (setting.value !== choice) void onStore(choice); }}>{choiceLabel(choice)}</button>
        {/each}
      </div>
    {:else if setting.type === 'choices'}
      <div class="setting-choices" role="group" aria-label={setting.label}>
        {#each setting.choices ?? [] as choice (choice)}
          <button type="button" class="g-btn g-btn-sm" aria-pressed={list.includes(choice)} disabled={busy}
            onclick={() => onStore((setting.choices ?? []).filter((other: string) => list.includes(other) !== (other === choice)))}>{choiceLabel(choice)}</button>
        {/each}
      </div>
    {:else if setting.type === 'links'}
      <CustomLinksEditor links={setting.value as CustomLink[]} disabled={busy} onSave={onStore} />
    {:else if setting.type === 'color'}
      <div class="setting-color">
        {#each accents as accent (accent)}<button class="settings-color-dot" type="button" aria-label={`Use ${accent}`} aria-pressed={setting.value === accent} disabled={busy} style:background={accent} onclick={() => onStore(accent)}></button>{/each}
        <input type="color" aria-label={`Pick ${setting.label.toLowerCase()}`} disabled={busy} value={String(setting.value || '#ffd060')} onchange={(event) => onStore(event.currentTarget.value)} />
        <input class="g-input settings-mono" aria-label={setting.label} placeholder="Default" autocomplete="off" spellcheck="false" disabled={busy} value={shown()}
          onkeydown={(event) => { if (event.key === 'Enter') event.currentTarget.blur(); }} onchange={(event) => storeText(event.currentTarget)} />
      </div>
    {:else if setting.type === 'upload_targets'}
      <UploadFoldersEditor folders={setting.value as UploadFolder[]} fixed={setting.folders_locked} disabled={busy} onSave={onStore} />
    {:else if setting.type === 'tags'}
      <TagListInput label={`Add to ${setting.label.toLowerCase()}`} tags={list} {busy} onChange={storeList} />
    {:else if setting.type === 'namespaces'}
      <TagListInput label={`Add to ${setting.label.toLowerCase()}`} tags={list} placeholder="add namespace" namespaces {busy} onChange={storeList} />
    {:else if setting.type === 'strings' || setting.type === 'ints'}
      <SettingListInput label={`Add to ${setting.label.toLowerCase()}`} items={list} disabled={busy} numeric={setting.type === 'ints'} onChange={storeList} />
    {:else}
      <div class="setting-number">
        {#if sliders.includes(setting.name)}
          <input type="range" aria-label={`${setting.label} slider`} min={setting.min} max={setting.max} disabled={busy} value={Number(setting.value)}
            oninput={(event) => (sliding = event.currentTarget.value)} onchange={(event) => storeSlider(event.currentTarget)} />
        {/if}
        <span class="setting-field" class:has-unit={setting.type === 'bytes' || setting.unit}><input {id} class="g-input" autocomplete="off" disabled={busy} inputmode={setting.type === 'bytes' ? 'decimal' : 'numeric'}
          value={sliding ?? shown()} onkeydown={(event) => { if (event.key === 'Enter') event.currentTarget.blur(); }} onchange={(event) => storeText(event.currentTarget)} />{#if setting.type === 'bytes' || setting.unit}<span>{setting.type === 'bytes' ? 'MiB' : setting.unit}</span>{/if}</span>
      </div>
    {/if}
  </div>
</div>

<style>
  .setting-choices {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .setting-choices button[aria-pressed='true'] {
    border-color: var(--accent-line);
    background: var(--accent-soft);
    color: var(--accent);
  }
</style>
