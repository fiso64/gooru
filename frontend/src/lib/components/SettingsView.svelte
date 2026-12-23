<script lang="ts">
  import { getContext, onMount, tick } from 'svelte';
  import { useQueryClient } from '@tanstack/svelte-query';
  import { ApiClient } from '$lib/api/client';
  import type { Setting, SettingChange } from '$lib/api/types';
  import { externalLinksKey } from '$lib/queries/externalLinks';
  import { smartSearchKey } from '$lib/queries/smartSearch';
  import { settingsPage } from '$lib/state/settingsPage.svelte';
  import { authState } from '$lib/stores/auth';
  import { refreshRuntimeConfigKey, type RefreshRuntimeConfig } from '$lib/stores/runtimeConfig';
  import { errorMessage } from '$lib/utils/format';
  import { configValue } from '$lib/utils/settings';
  import Icon from './Icon.svelte';
  import PasswordDialog from './PasswordDialog.svelte';
  import SettingRow from './SettingRow.svelte';

  let {
    username,
    onLogout,
    onChangePassword
  } = $props<{
    username: string;
    onLogout: () => void;
    onChangePassword: (currentPassword: string, newPassword: string) => Promise<void>;
  }>();

  const queryClient = useQueryClient();
  const refreshRuntimeConfig = getContext<RefreshRuntimeConfig | undefined>(refreshRuntimeConfigKey);
  const initial = $derived((username || 'g').slice(0, 1).toUpperCase());
  let main = $state<HTMLElement>();
  let passwordDialogOpen = $state(false);
  let passwordNotice = $state('');
  let loadError = $state('');
  let busyName = $state('');
  let errors = $state<Record<string, string>>({});

  const settings = $derived(settingsPage.data?.settings ?? []);
  // Options no settings policy opens up are listed by their config file name.
  const fileOnly = $derived(settings.filter((setting) => setting.locked === 'file_only'));
  const sections = $derived([...Map.groupBy(settings.filter((setting) => setting.locked !== 'file_only'), (setting) => setting.group)]);

  onMount(() => {
    void load();
    void tick().then(() => {
      if (main) main.scrollTop = settingsPage.scrollTop;
      if (settingsPage.focus) document.querySelector<HTMLElement>(settingsPage.focus)?.focus({ preventScroll: true });
      settingsPage.focus = '';
    });
  });

  async function load() {
    try {
      settingsPage.data = await new ApiClient($authState.csrfToken).getSettings();
      loadError = '';
    } catch (error) {
      loadError = errorMessage(error);
    }
  }

  async function store(setting: Setting, change: Omit<SettingChange, 'name'>): Promise<boolean> {
    if (busyName) return false;
    busyName = setting.name;
    try {
      settingsPage.data = await new ApiClient($authState.csrfToken).updateSettings([{ name: setting.name, ...change }]);
      delete errors[setting.name];
    } catch (error) {
      errors[setting.name] = errorMessage(error);
      return false;
    } finally {
      busyName = '';
    }
    if (setting.name === 'ui.theme') settingsPage.focus = '.theme-picker [aria-pressed="true"]';
    if (setting.name === 'ui.hidden_tags') void queryClient.invalidateQueries({ queryKey: ['files'] });
    if (setting.name === 'ui.hidden_tags' || setting.name === 'ui.unlisted_namespaces' || setting.name.startsWith('uploads.') || setting.name.startsWith('smart_search.')) void queryClient.invalidateQueries({ queryKey: ['library'] });
    if (setting.name === 'smart_search.enabled') void queryClient.invalidateQueries({ queryKey: smartSearchKey });
    if (setting.name === 'ui.search_engines' || setting.name === 'ui.custom_links') void queryClient.invalidateQueries({ queryKey: externalLinksKey });
    // The change is stored even if showing it now fails; a reload catches up.
    if (setting.name.startsWith('ui.') || setting.name.startsWith('media.') || setting.name.startsWith('smart_search.')) await refreshRuntimeConfig?.().catch(() => undefined);
    return true;
  }

  async function changePassword(currentPassword: string, newPassword: string) {
    await onChangePassword(currentPassword, newPassword);
    passwordNotice = 'Password updated.';
  }
</script>

<main class="main" bind:this={main} onscroll={() => (settingsPage.scrollTop = main?.scrollTop ?? 0)}>
  <div class="page settings-page">
    <div class="page-header">
      <h1>Settings</h1>
      {#if settingsPage.data?.policy === 'config_only'}<p>These can only be changed in the config file.</p>
      {:else if settingsPage.data?.policy === 'prefer_config'}<p>Anything set in the config file can only be changed there.</p>{/if}
    </div>

    <section class="settings-section" aria-labelledby="settings-account">
      <h2 id="settings-account">Account</h2>
      <div class="g-card">
        <div class="setting-row">
          <div class="settings-account"><span class="settings-avatar">{initial}</span> {username || 'guest'}</div>
          <div class="setting-control">
            <button class="g-btn g-btn-sm" type="button" onclick={() => { passwordNotice = ''; passwordDialogOpen = true; }}>Change password…</button>
            <button class="g-btn g-btn-sm" type="button" onclick={onLogout}><Icon name="logout" size={13} /> Sign out</button>
          </div>
          {#if passwordNotice}<p class="settings-success" role="status">{passwordNotice}</p>{/if}
        </div>
      </div>
    </section>

    {#if loadError}<p class="setting-error" role="alert">{loadError}</p>{/if}

    {#each sections as [group, rows] (group)}
      <section class="settings-section" aria-labelledby={`settings-${group}`}>
        <h2 id={`settings-${group}`}>{group}</h2>
        <div class="g-card">
          {#each rows as setting (setting.name)}
            <SettingRow {setting} busy={busyName === setting.name} error={errors[setting.name] ?? ''}
              onStore={(value) => store(setting, { value })}
              onReset={() => void store(setting, { unset: true })}
              onError={(message) => { if (message) errors[setting.name] = message; else delete errors[setting.name]; }} />
          {/each}
        </div>
      </section>
    {/each}

    {#if fileOnly.length}
      <section class="settings-section" aria-labelledby="settings-file">
        <div>
          <h2 id="settings-file">Config file</h2>
          <p>Change these in the config file, then restart Gooru.</p>
        </div>
        <dl class="settings-file">
          {#each fileOnly as setting (setting.name)}
            <div data-setting={setting.name}><dt title={setting.description}>{setting.name}</dt><dd>{configValue(setting, setting.value)}</dd></div>
          {/each}
        </dl>
      </section>
    {/if}
  </div>
</main>

{#if passwordDialogOpen}
  <PasswordDialog onCancel={() => (passwordDialogOpen = false)} onChange={changePassword} />
{/if}
