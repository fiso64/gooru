<script lang="ts">
  import { onMount } from 'svelte';
  import { useQueryClient } from '@tanstack/svelte-query';
  import type { FileItem } from '$lib/api/types';
  import { createFileContentMutation } from '$lib/queries/files';
  import { keepTextDraft, readTextDraft } from '$lib/state/textDrafts';
  import { authState } from '$lib/stores/auth';
  import { formatEditableText, parseEditableText, type EditableText } from '$lib/utils/editableText';
  import { contentErrorMessage, isDuplicateContent } from '$lib/utils/fileContent';
  import type { CodeEditor } from '$lib/utils/codeEditor';
  import { isMarkdown } from '$lib/utils/media';
  import { matchesShortcut } from '$lib/utils/keyboard';
  import { hasBlockingModal } from '$lib/utils/modal';
  import ActionDialog from './ActionDialog.svelte';

  let { file, dirty = $bindable(false), onSaved, onCancel } = $props<{
    file: FileItem;
    dirty?: boolean;
    onSaved: (file: FileItem) => void;
    onCancel: () => void;
  }>();

  const mutation = createFileContentMutation(() => $authState.csrfToken, useQueryClient());

  let host: HTMLDivElement;
  let editor: CodeEditor | undefined;
  let original = $state.raw<EditableText | undefined>();
  let text = '';
  let error = $state('');
  let duplicate = $state('');

  onMount(() => {
    const request = new AbortController();
    void load(request.signal);
    return () => {
      request.abort();
      editor?.destroy();
    };
  });

  async function load(signal: AbortSignal) {
    try {
      const [response, { createCodeEditor }] = await Promise.all([
        fetch(file.media_urls.content, { credentials: 'same-origin', signal }),
        import('$lib/utils/codeEditor')
      ]);
      if (!response.ok) throw new Error(`Unable to load the file (HTTP ${response.status}).`);
      const parsed = parseEditableText(new Uint8Array(await response.arrayBuffer()));
      if (signal.aborted) return;
      if (!parsed) {
        error = 'This file is not UTF-8 text, so it can only be read here.';
        return;
      }
      original = parsed;
      text = readTextDraft(file) ?? parsed.text;
      dirty = text !== parsed.text;
      editor = createCodeEditor({ parent: host, text, label: `Text of ${file.name}`, markdown: isMarkdown(file), onChange: edited });
    } catch (reason) {
      if (!signal.aborted) error = contentErrorMessage(reason);
    }
  }

  function edited(value: string) {
    text = value;
    dirty = text !== original?.text;
    keepTextDraft(file, dirty ? text : undefined);
  }

  async function save(allowDuplicate = false) {
    if (!original || !dirty || mutation.isPending) return;
    error = '';
    duplicate = '';
    editor?.setReadOnly(true);
    try {
      const saved = await mutation.mutateAsync({ file, content: new Blob([formatEditableText(text, original)]), allowDuplicate });
      keepTextDraft(file, undefined);
      dirty = false;
      onSaved(saved);
    } catch (reason) {
      if (isDuplicateContent(reason)) duplicate = contentErrorMessage(reason);
      else error = contentErrorMessage(reason);
      editor?.setReadOnly(false);
    }
  }

  /** Escape closes the search panel of the editor first. */
  function closesSearch(event: KeyboardEvent) {
    return event.target instanceof Node && host.contains(event.target) && Boolean(host.querySelector('.cm-search'));
  }

  function handleKeydown(event: KeyboardEvent) {
    if (hasBlockingModal()) return;
    if (matchesShortcut(event, 's', { ctrl: true }) || matchesShortcut(event, 's', { meta: true })) {
      event.preventDefault();
      event.stopPropagation();
      void save();
    } else if (matchesShortcut(event, 'Escape') && !document.fullscreenElement && !closesSearch(event) && !mutation.isPending) {
      event.preventDefault();
      event.stopPropagation();
      onCancel();
    }
  }

  function warnBeforeUnload(event: BeforeUnloadEvent) {
    if (dirty) event.preventDefault();
  }
</script>

<svelte:window onkeydowncapture={handleKeydown} onbeforeunload={warnBeforeUnload} />

<div class="text-editor">
  <div class="editor-page" class:unavailable={error && !original}>
    <div class="editor-bar">
      {#if error}
        <span class="editor-status error" role="alert">{error}</span>
      {:else}
        <span class="editor-status" role="status">{mutation.isPending ? 'Saving…' : dirty ? 'Unsaved changes' : original ? 'No changes yet' : 'Loading…'}</span>
      {/if}
      <button class="g-btn g-btn-sm" type="button" disabled={mutation.isPending} onclick={onCancel}>{original ? 'Cancel' : 'Close'}</button>
      {#if original}
        <button class="g-btn g-btn-sm g-btn-primary" type="button" title="Save (Ctrl+S)" disabled={!dirty || mutation.isPending} onclick={() => void save()}>Save</button>
      {/if}
    </div>
    <div bind:this={host} class="editor-text"></div>
  </div>
</div>

{#if duplicate}
  <ActionDialog
    title="Already in the library"
    description={`${duplicate} Files with the same content share their tags, so the tags of both would be combined.`}
    confirmText="Save anyway"
    input={false}
    onCancel={() => (duplicate = '')}
    onConfirm={() => void save(true)}
  />
{/if}

<style>
  .text-editor {
    position: absolute;
    inset: 0;
    z-index: 2;
    padding: 36px 72px;
  }

  .editor-page {
    display: flex;
    flex-direction: column;
    box-sizing: border-box;
    max-width: 920px;
    height: 100%;
    margin: 0 auto;
    border: 1px solid var(--border);
    border-radius: var(--r-2);
    background: var(--bg);
    overflow: hidden;
  }

  .editor-page.unavailable { height: auto; }
  .editor-page.unavailable .editor-bar { border-bottom: 0; }
  .editor-page:focus-within { border-color: var(--border-strong); }

  .editor-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 12px 10px 48px;
    border-bottom: 1px solid var(--border);
  }

  .editor-status {
    flex: 1;
    min-width: 0;
    color: var(--text-2);
    font-size: 13px;
  }

  .editor-status.error { color: var(--danger); }

  .editor-text {
    --editor-padding: 28px;
    --editor-margin: 48px;
    flex: 1;
    min-height: 0;
    font: 400 14px/1.65 var(--font-mono);
  }

  .unavailable .editor-text { display: none; }

  @media (max-width: 800px) {
    .text-editor { padding: 52px 12px 12px; }
    .editor-bar { padding-left: 18px; }
    /* Phones zoom in on smaller text. */
    .editor-text { --editor-padding: 18px; --editor-margin: 18px; font-size: 16px; }
  }
</style>
