<script lang="ts">
  import { getContext } from 'svelte';
  import { useQueryClient } from '@tanstack/svelte-query';
  import { ApiClient } from '$lib/api/client';
  import { createSmartSearchQuery } from '$lib/queries/smartSearch';
  import { settingsPage } from '$lib/state/settingsPage.svelte';
  import { authState } from '$lib/stores/auth';
  import { refreshRuntimeConfigKey, type RefreshRuntimeConfig } from '$lib/stores/runtimeConfig';
  import { errorMessage } from '$lib/utils/format';
  import SmartSearchStatus from './SmartSearchStatus.svelte';

  /** Asks once per server whether to use smart search, then shows how far it is. */
  let { accepted = $bindable(false), onAnswer, onClose }: {
    accepted?: boolean;
    /** Called when an answer is stored, as the buttons go away with the focus. */
    onAnswer: () => void;
    onClose: () => void;
  } = $props();

  const queryClient = useQueryClient();
  const query = createSmartSearchQuery(() => accepted);
  const refreshRuntimeConfig = getContext<RefreshRuntimeConfig | undefined>(refreshRuntimeConfigKey);
  let saving = $state(false);
  let error = $state('');

  async function answer(value: boolean) {
    if (saving) return;
    saving = true;
    error = '';
    try {
      settingsPage.data = await new ApiClient($authState.csrfToken).updateSettings([{ name: 'smart_search.enabled', value }]);
      accepted = value;
      onAnswer();
      void queryClient.invalidateQueries({ queryKey: ['library'] });
      await refreshRuntimeConfig?.();
    } catch (cause) {
      error = errorMessage(cause);
    } finally {
      saving = false;
    }
  }
</script>

<!-- Pressing a button must not take the focus from the input, which would close this. -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<div class="smart-offer" role="group" aria-label="Smart search" onmousedown={(event) => event.preventDefault()} onclick={(event) => event.stopPropagation()}
  onkeydown={(event) => { if (event.key === 'Escape') { event.preventDefault(); onClose(); } }}>
  {#if accepted}
    <strong>Smart search</strong>
    <SmartSearchStatus />
    {#if query.data?.activity}<p>You can keep using Gooru in the meantime.</p>{/if}
  {:else}
    <strong>Search by describing a picture?</strong>
    <p>Smart search finds photos, videos and comics from words like “red car at night”, without any tags.</p>
    <p>It runs on this server and sends nothing about your library anywhere. Turning it on downloads 1.4 GB, then looks at every file once in the background, using up to 1 GB of memory.</p>
    {#if error}<p class="setting-error" role="alert">{error}</p>{/if}
    <div class="smart-offer-actions">
      <button class="g-btn g-btn-sm g-btn-primary" type="button" disabled={saving} onclick={() => answer(true)}>Turn on</button>
      <button class="g-btn g-btn-sm" type="button" disabled={saving} onclick={() => answer(false)}>No thanks</button>
      <span>You can change this in Settings.</span>
    </div>
  {/if}
</div>

<style>
  .smart-offer {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    right: 0;
    z-index: 30;
    padding: 16px 18px;
    border: 1px solid var(--border);
    border-radius: var(--r-3);
    background: var(--bg-2);
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.55);
    color: var(--text-2);
    font-size: 13px;
    line-height: 1.5;
    cursor: default;
  }

  .smart-offer strong {
    color: var(--text);
    font-size: 14px;
  }

  .smart-offer :global(p) {
    max-width: 75ch;
    margin: 4px 0 0;
  }

  .smart-offer-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-top: 14px;
  }

  .smart-offer-actions span {
    margin-left: 4px;
    color: var(--text-3);
    font-size: 12px;
  }

  :global(.gooru-theme-booru-style) .smart-offer {
    padding: 12px 14px;
    border-radius: 0;
    background: var(--booru-suggestion-bg);
    box-shadow: var(--booru-suggestion-shadow);
  }
</style>
