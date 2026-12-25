import { tick } from 'svelte';
import { isEditableShortcutTarget, matchesShortcut, matchesShortcutModifiers } from './keyboard';

/** Printable characters (including punctuation) belong to the editor, not viewer shortcuts. */
export function isViewerTagTextKey(key: string): boolean {
  return (key.length === 1 && key !== ' ') || key === 'Dead' || key === 'Process' || key === 'Unidentified';
}

/** Only a focused empty tag input for the current viewer file yields non-text keys. */
export function isEmptyViewerTagShortcut(event: KeyboardEvent, fileID: string): boolean {
  // Only explicitly defined shifted viewer actions may leave an empty editor.
  // Shift+Escape/Tab/Space and other modified keys keep native input ownership.
  const shiftedViewerAction = matchesShortcutModifiers(event, { shift: true })
    && (event.key === 'ArrowLeft' || event.key === 'ArrowRight' || event.key === 'Delete');
  if (event.defaultPrevented || event.isComposing || !(matchesShortcutModifiers(event) || shiftedViewerAction) || isViewerTagTextKey(event.key)) return false;
  return event.target instanceof HTMLInputElement && event.target.id === `tags-${fileID}` && event.target.value === '';
}

/** Focuses the tag input of whichever viewer is open now. */
export function focusViewerTagInput() {
  document.querySelector<HTMLInputElement>('.lightbox-aside .tag-editor input')?.focus();
}

export type ViewerTagKeyActions = {
  /** Focuses the tag input, after moving that of the new file. */
  focusTagInput: (mode: 'add' | 'remove') => void;
  onPrev: () => void | Promise<void>;
  onNext: () => void | Promise<void>;
};

/**
 * The keys for tagging one file after another: `t` and `u` focus the tag input, and
 * Left and Right in an empty one go to another file and stay in the input.
 * Returns whether the key was one of them.
 */
export function handleViewerTagKey(event: KeyboardEvent, fileID: string, actions: ViewerTagKeyActions): boolean {
  const left = matchesShortcut(event, 'ArrowLeft');
  if ((left || matchesShortcut(event, 'ArrowRight')) && isEmptyViewerTagShortcut(event, fileID)) {
    event.preventDefault();
    event.stopPropagation();
    (event.target as HTMLInputElement).blur();
    // Navigation can await a server-side window lookup. Focus the new file's
    // tag input only after the selected file has actually changed.
    void Promise.resolve(left ? actions.onPrev() : actions.onNext())
      .then(() => tick())
      .then(() => actions.focusTagInput('add'))
      .catch(() => undefined);
    return true;
  }
  const untag = matchesShortcut(event, 'u');
  if (!(untag || matchesShortcut(event, 't')) || isEditableShortcutTarget(event.target)) return false;
  event.preventDefault();
  event.stopPropagation();
  actions.focusTagInput(untag ? 'remove' : 'add');
  return true;
}
