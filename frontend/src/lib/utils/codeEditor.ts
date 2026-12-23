import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
import { markdown, markdownLanguage } from '@codemirror/lang-markdown';
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { highlightSelectionMatches, search, searchKeymap } from '@codemirror/search';
import { Compartment, EditorSelection, EditorState, type ChangeSpec } from '@codemirror/state';
import { drawSelection, EditorView, keymap } from '@codemirror/view';
import { tags } from '@lezer/highlight';

export type CodeEditor = {
  setReadOnly: (value: boolean) => void;
  destroy: () => void;
};

const highlighting = HighlightStyle.define([
  { tag: tags.heading1, fontSize: '1.5em', lineHeight: '1.4', fontWeight: '700' },
  { tag: tags.heading2, fontSize: '1.28em', lineHeight: '1.4', fontWeight: '700' },
  { tag: tags.heading3, fontSize: '1.12em', fontWeight: '700' },
  { tag: [tags.heading4, tags.heading5, tags.heading6], fontWeight: '700' },
  { tag: tags.strong, fontWeight: '700' },
  { tag: tags.emphasis, fontStyle: 'italic' },
  { tag: tags.strikethrough, textDecoration: 'line-through' },
  { tag: tags.link, color: 'var(--accent)' },
  { tag: tags.quote, color: 'var(--text-2)', fontStyle: 'italic' },
  { tag: tags.monospace, color: 'var(--ok)' },
  // HTML in between.
  { tag: [tags.tagName, tags.attributeName, tags.comment, tags.character], color: 'var(--text-2)' },
  // The signs that make up the formatting stand back behind the text.
  { tag: [tags.url, tags.processingInstruction, tags.contentSeparator, tags.labelName, tags.angleBracket, tags.meta], color: 'var(--text-3)', fontWeight: '400', fontStyle: 'normal', textDecoration: 'none' }
]);

const theme = EditorView.theme({
  '&': { height: '100%', backgroundColor: 'transparent', color: 'var(--text)' },
  '&.cm-focused': { outline: '0' },
  '.cm-scroller': { font: 'inherit', overflow: 'auto', scrollbarColor: 'var(--border-strong) transparent' },
  '.cm-content': { padding: 'var(--editor-padding) 0', caretColor: 'var(--accent)' },
  '.cm-line': { padding: '0 var(--editor-margin)' },
  '.cm-cursor': { borderLeft: '2px solid var(--accent)' },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground': { background: 'color-mix(in oklab, var(--accent) 28%, transparent)' },
  '.cm-content ::selection, .cm-line::selection': { color: 'inherit !important', background: 'transparent !important' },
  '.cm-searchMatch, .cm-selectionMatch': { backgroundColor: 'color-mix(in oklab, var(--accent) 22%, transparent)' },
  '.cm-searchMatch-selected': { backgroundColor: 'color-mix(in oklab, var(--accent) 48%, transparent)' },
  '.cm-panels': { backgroundColor: 'transparent', color: 'var(--text)', borderColor: 'var(--border)' },
  '.cm-panels-top': { borderBottom: '1px solid var(--border)' },
  '.cm-panel.cm-search': { display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '6px 8px', padding: '10px 40px 10px 12px', fontFamily: 'var(--font-ui)' },
  '.cm-panel.cm-search br': { display: 'none' },
  '.cm-panel.cm-search label': { display: 'inline-flex', alignItems: 'center', gap: '5px', margin: '0', fontSize: '12px', color: 'var(--text-2)' },
  '.cm-panel.cm-search input[type=checkbox]': { margin: '0', accentColor: 'var(--accent)' },
  '.cm-panel.cm-search .cm-textfield': { width: '130px', margin: '0', padding: '5px 8px', border: '1px solid var(--border)', borderRadius: 'var(--r-2)', background: 'var(--surface)', color: 'var(--text)', fontSize: '13px' },
  '.cm-panel.cm-search .cm-button': { margin: '0', padding: '5px 10px', border: '1px solid var(--border)', borderRadius: 'var(--r-2)', background: 'var(--surface)', backgroundImage: 'none', color: 'var(--text)', fontSize: '12px', textTransform: 'capitalize', cursor: 'pointer' },
  '.cm-panel.cm-search [name=close]': { top: '10px', right: '12px', width: '28px', height: '28px', color: 'var(--text-2)', fontSize: '18px', cursor: 'pointer' }
});

/** Puts the marks around each selection, or takes them away if they are there. */
function toggleMarks(mark: string) {
  return (view: EditorView) => {
    if (view.state.readOnly) return false;
    const size = mark.length;
    view.dispatch(view.state.update(view.state.changeByRange((range) => {
      const { doc } = view.state;
      const marked = doc.sliceString(Math.max(0, range.from - size), range.from) === mark && doc.sliceString(range.to, range.to + size) === mark
        // One star of bold text is not a mark of its own.
        && !(size === 1 && doc.sliceString(range.to, range.to + 2) === mark + mark && doc.sliceString(range.to, range.to + 3) !== mark.repeat(3));
      const changes: ChangeSpec = marked
        ? [{ from: range.from - size, to: range.from }, { from: range.to, to: range.to + size }]
        : [{ from: range.from, insert: mark }, { from: range.to, insert: mark }];
      const shift = marked ? -size : size;
      return { changes, range: EditorSelection.range(range.anchor + shift, range.head + shift) };
    }), { userEvent: 'input', scrollIntoView: true }));
    return true;
  };
}

export function createCodeEditor(options: {
  parent: HTMLElement;
  text: string;
  label: string;
  markdown: boolean;
  onChange: (text: string) => void;
}): CodeEditor {
  const readOnly = new Compartment();
  const view = new EditorView({
    parent: options.parent,
    state: EditorState.create({
      doc: options.text,
      extensions: [
        history(),
        drawSelection(),
        EditorState.allowMultipleSelections.of(true),
        EditorState.tabSize.of(4),
        EditorView.lineWrapping,
        search({ top: true }),
        highlightSelectionMatches(),
        readOnly.of(EditorState.readOnly.of(false)),
        EditorView.contentAttributes.of({ 'aria-label': options.label, spellcheck: 'true' }),
        options.markdown
          ? [
              // Enter continues lists and quotes.
              markdown({ base: markdownLanguage, completeHTMLTags: false }),
              syntaxHighlighting(highlighting),
              keymap.of([{ key: 'Mod-b', run: toggleMarks('**') }, { key: 'Mod-i', run: toggleMarks('*') }])
            ]
          : [],
        keymap.of([...searchKeymap, ...historyKeymap, ...defaultKeymap]),
        theme,
        EditorView.updateListener.of((update) => {
          if (update.docChanged) options.onChange(update.state.doc.toString());
        })
      ]
    })
  });
  view.focus();
  return {
    setReadOnly: (value) => view.dispatch({ effects: readOnly.reconfigure(EditorState.readOnly.of(value)) }),
    destroy: () => view.destroy()
  };
}
