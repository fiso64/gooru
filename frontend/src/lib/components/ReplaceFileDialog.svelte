<script lang="ts">
  import { useQueryClient } from '@tanstack/svelte-query';
  import type { FileItem } from '$lib/api/types';
  import { createFileContentMutation } from '$lib/queries/files';
  import { authState } from '$lib/stores/auth';
  import { contentErrorMessage, isDuplicateContent, nameAfterReplacing } from '$lib/utils/fileContent';
  import ActionDialog from './ActionDialog.svelte';

  let { file, onReplaced } = $props<{ file: FileItem; onReplaced: (file: FileItem) => void }>();

  const mutation = createFileContentMutation(() => $authState.csrfToken, useQueryClient());

  let input: HTMLInputElement;
  let chosen = $state<File | undefined>();
  let duplicate = $state('');
  let error = $state('');

  const description = $derived.by(() => {
    if (!chosen) return '';
    if (duplicate) return `${duplicate} Files with the same content share their tags, so the tags of both would be combined.`;
    const name = nameAfterReplacing(file, chosen);
    return `"${chosen.name}" takes the place of "${file.name}"${name === file.name ? '' : `, which becomes "${name}"`}. `
      + 'The tags stay. The old version is not kept.';
  });

  export function start() {
    input.click();
  }

  function choose() {
    chosen = input.files?.[0];
    duplicate = '';
    error = '';
    // Choosing the same file again should ask again.
    input.value = '';
  }

  async function replace() {
    if (!chosen) return;
    error = '';
    try {
      const replaced = await mutation.mutateAsync({ file, content: chosen, extension: chosen.name.match(/[^.](\.[^.]+)$/)?.[1], allowDuplicate: Boolean(duplicate) });
      chosen = undefined;
      onReplaced(replaced);
    } catch (reason) {
      if (isDuplicateContent(reason)) duplicate = contentErrorMessage(reason);
      else error = contentErrorMessage(reason);
    }
  }
</script>

<input bind:this={input} type="file" hidden aria-label={`New content for ${file.name}`} onchange={choose} />

{#if chosen}
  <ActionDialog
    title={duplicate ? 'Already in the library' : 'Replace file'}
    {description}
    confirmText={mutation.isPending ? 'Replacing…' : duplicate ? 'Replace anyway' : 'Replace'}
    destructive
    input={false}
    busy={mutation.isPending}
    {error}
    onCancel={() => (chosen = undefined)}
    onConfirm={replace}
  />
{/if}
