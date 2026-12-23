<script lang="ts">
  import { flushSync, tick } from 'svelte';
  import Icon from './Icon.svelte';
  import SmartSearchOffer from './SmartSearchOffer.svelte';
  import { specialSearchSuggestions } from '$lib/search/specialSuggestions';
  import {
    balancedRange,
    conjunctionTerms,
    enclosingCloseIndex,
    excludeSearchItem,
    highlightSearchQuery,
    insideQuote,
    isSmartToken,
    lexSearchQuery,
    matchingParen,
    parseSearchQuery,
    parseSearchToken,
    removeSearchItem,
    removeSearchRange,
    searchItemsToQuery,
    searchTokenToString,
    smartDescription,
    withSmartDescription,
    wrapSearchItems,
    type SearchItem,
    type SearchToken
  } from '$lib/search/tokens';
  import { rankCompletionCandidates } from '$lib/utils/completionRanking';
  import { authState } from '$lib/stores/auth';
  import { hasRuntimeCapability, runtimeCapability, runtimeConfig } from '$lib/stores/runtimeConfig';
  import { createSmartSearchQuery, smartSearchSettled } from '$lib/queries/smartSearch';
  import { plainTagSuggestions } from '$lib/utils/tagSuggestions';
  import { hasCommandModifier, matchesShortcut, matchesShortcutModifiers, searchShortcutAction } from '$lib/utils/keyboard';
  import { keepActiveCompletionVisible } from '$lib/utils/completionVisibility';
  import { moveCompletionIndex } from '$lib/utils/completionNavigation';

  type TagLike = { name?: string; tag?: string; namespace?: string; value?: string; count?: number };
  type SuggestionLike = { name: string; value?: string; count?: number };
  type MetaTagLike = { syntax: string; hint: string; requires_value: boolean };
  type SearchPresentation = 'tokens' | 'text';
  type SuggestionItem = {
    kind: 'namespace' | 'tag' | 'valueless' | 'value' | 'special';
    commit: string;
    ns: string;
    val: string;
    count?: number;
    hint?: string;
    partial?: boolean;
  };
  type SuggestionGroup = { items: SuggestionItem[] };
  type CompletionContext = { prefix: string; fragment: string; suffix: string; tokens: SearchToken[] };

  const defaultPlaceholder = 'tag, namespace:value, -exclude, a | b, (group), @metatag';
  const operatorKeys = new Set(['(', ')', '|']);

  let {
    value,
    suggestions,
    metaTags,
    tags,
    onDraftInput,
    onCommit,
    presentation = 'tokens',
    placeholder = defaultPlaceholder,
    showShortcutHint = true,
    enableSlashShortcut = true,
    embedded = false,
    label = 'Search library',
    onSubmit
  } = $props<{
    value: string;
    suggestions: SuggestionLike[];
    metaTags: MetaTagLike[];
    tags: TagLike[];
    onDraftInput: (value: string) => void;
    onCommit: (value: string) => void;
    presentation?: SearchPresentation;
    placeholder?: string;
    showShortcutHint?: boolean;
    enableSlashShortcut?: boolean;
    /** A field of a form, next to the page's own search bar: no global shortcuts. */
    embedded?: boolean;
    label?: string;
    /** Enter with nothing left to complete or add. */
    onSubmit?: () => void;
  }>();

  const uid = $props.id();
  const listID = $derived(embedded ? `${uid}-suggestions` : 'searchbar-suggestions');

  // Token presentation: structured items with the input sitting at `cursor`.
  let items = $state<SearchItem[]>([]);
  let cursor = $state(0);
  // Selection of more than the text of the input, which the browser selects itself. Its
  // ends count everything in the bar in order: a pill, the boxed minus and a character
  // are one step each. It is separate from `cursor` so selecting never moves the input
  // (and the layout under the pointer).
  let anchor = $state<number | null>(null);
  let head = $state<number | null>(null);
  // Mouse drag in progress, and whether the click that ends it should be ignored.
  let drag: { origin: number; x: number; y: number; moved: boolean } | null = null;
  let suppressClick = false;
  let touched = false;
  // Text presentation: raw text, caret position and horizontal scroll of the input.
  let draft = $state('');
  let caret = $state(0);
  let scrollOffset = $state(0);
  let open = $state(false);
  let active = $state(0);
  let inputRef = $state<HTMLInputElement | undefined>();
  let rootRef = $state<HTMLDivElement | undefined>();
  let suggestionsRef = $state<HTMLUListElement | undefined>();
  let lastSyncedValue = $state('');

  const textMode = $derived(presentation === 'text');
  // While on, the input takes a description of a picture instead of tags.
  let smart = $state(false);
  // The minus in front of the description, shown as a box instead of in the text.
  let smartMinus = $state(false);
  const smartPlaceholder = $derived(smartMinus ? 'Describe what to avoid' : 'Describe what to find');
  const smartAvailable = $derived(!embedded && hasRuntimeCapability($runtimeConfig, runtimeCapability.smartSearch));
  // Focusing the empty bar asks whether to use smart search, until someone answers.
  let engaged = $state(false);
  let smartAccepted = $state(false);
  const smartOffer = $derived(!embedded && $authState.user?.role === 'admin' && hasRuntimeCapability($runtimeConfig, runtimeCapability.smartSearchOffer));
  const showSmartOffer = $derived(engaged && !draft && items.length === 0 && (smartOffer || smartAccepted));
  // Followed while the bar is not in use too, so that it does not report old progress.
  const smartStatus = createSmartSearchQuery(() => smartAccepted);
  // The text input cannot show the other terms next to the description.
  const smartRest = $derived(textMode && smart ? withSmartDescription(lastSyncedValue, '') : '');
  const tagItems = $derived(normalizeTags(tags, suggestions));
  const completionContext = $derived<CompletionContext>(
    textMode
      ? textCompletionContext(draft, caret)
      : { prefix: '', fragment: draft, suffix: '', tokens: conjunctionTerms(items, cursor) }
  );
  const groups = $derived(computeSuggestions(completionContext.fragment, completionContext.tokens, tagItems, metaTags));
  const flat = $derived(groups.flatMap((group) => group.items));
  const highlight = $derived(textMode ? highlightSearchQuery(draft) : []);
  const itemsBeforeCursor = $derived(items.slice(0, cursor));
  const itemsAfterCursor = $derived(items.slice(cursor));
  const selection = $derived<[number, number] | null>(
    anchor === null || head === null || anchor === head ? null : [Math.min(anchor, head), Math.max(anchor, head)]
  );
  // Where the text of the input starts and ends in a selection.
  const textStart = $derived(cursor + (smart && smartMinus ? 1 : 0));
  const textEnd = $derived(textStart + draft.length);
  const barLength = $derived(items.length + textEnd - cursor);
  // The pills that wrapping or deleting the selection affects: grown so groups stay whole.
  const selectedRange = $derived.by(() => {
    if (!selection) return null;
    const [start, end] = [itemPoint(selection[0]), itemPoint(selection[1])];
    return start === end ? null : balancedRange(items, start, end);
  });
  const selectedText = $derived<[number, number]>(selection ? [textPoint(selection[0]), textPoint(selection[1])] : [0, 0]);
  const minusSelected = $derived(selection !== null && textStart > cursor && selection[0] <= cursor && selection[1] >= textStart);

  $effect(() => {
    if (value === lastSyncedValue) return;
    if (textMode) {
      const searched = smartAvailable ? smartDescription(value) : '';
      items = [];
      cursor = 0;
      smart = Boolean(searched);
      setDescription(searched);
      if (!smart) draft = value;
      caret = draft.length;
    } else {
      const searched = smartAvailable ? smartDescription(value) : '';
      const previous = smartDescription(lastSyncedValue);
      lastSyncedValue = value;
      items = parseSearchQuery(value);
      cursor = items.length;
      clearSelection();
      draft = '';
      // One that was turned into a pill stays a pill.
      if (searched && (smart || searched !== previous)) editDescription();
      else if (previous && !searched) {
        smart = false;
        smartMinus = false;
      }
    }
    open = false;
    lastSyncedValue = value;
  });

  $effect(() => {
    if (smart && !smartAvailable) toggleSmart();
  });

  $effect(() => {
    if (smartAccepted && !showSmartOffer && smartStatus.data && smartSearchSettled(smartStatus.data)) smartAccepted = false;
  });

  $effect(() => {
    if (active >= flat.length) active = 0;
  });

  $effect(() => {
    active;
    if (!open) return;
    void tick().then(() => keepActiveCompletionVisible(suggestionsRef));
  });

  // Browsers show the text cursor right after it moves within a text, and only then go
  // on blinking. Between pills the empty input itself does not change, so make it.
  $effect(() => {
    void [cursor, items, selection];
    const input = inputRef;
    if (textMode || draft || !input || document.activeElement !== input) return;
    input.value = ' ';
    input.setSelectionRange(1, 1);
    input.value = '';
  });

  function setDescription(text: string) {
    smartMinus = /^\s*-/.test(text);
    draft = text.replace(/^\s*-\s*/, '');
  }

  function description(): string {
    return `${smartMinus ? '-' : ''}${draft}`;
  }

  function removeMinus() {
    smartMinus = false;
    commitDescription();
    inputRef?.focus();
  }

  /** Moves the description from its pill into the input. */
  function editDescription() {
    smart = true;
    items = items.filter((item) => item.kind !== 'term' || item.token.ns.toLowerCase() !== '@smart');
    cursor = items.length;
    clearSelection();
    setDescription(draft.trim() ? draft : smartDescription(lastSyncedValue));
  }

  /** Turns the description into a pill. Text that was never searched stays, to be used for tags. */
  function leaveDescription() {
    const searched = Boolean(smartDescription(lastSyncedValue));
    const rest = searchItemsToQuery(items);
    const next = searched ? parseSearchQuery(draft.trim() ? withSmartDescription(rest, description()) : rest) : items;
    if (!searched) draft = description();
    smart = false;
    smartMinus = false;
    if (!searched) return;
    draft = '';
    setItems(next, next.length);
  }

  function toggleSmart() {
    if (!textMode) {
      if (smart) leaveDescription();
      else editDescription();
    } else {
      smart = !smart;
      // Text typed in the wrong mode is kept as the description.
      if (smart) setDescription(draft.trim() === lastSyncedValue ? smartDescription(lastSyncedValue) : draft);
      else {
        draft = lastSyncedValue;
        smartMinus = false;
      }
      placeCaret(draft.length);
    }
    open = false;
    onDraftInput('');
    inputRef?.focus();
  }

  function commitDescription() {
    const query = withSmartDescription(lastSyncedValue, description());
    if (textMode) {
      lastSyncedValue = query;
      onCommit(query);
      return;
    }
    setItems(items, items.length);
  }

  function editDescriptionPill() {
    editDescription();
    void tick().then(() => {
      inputRef?.focus();
      inputRef?.select();
    });
  }

  function beginFilenameSearch() {
    if (smart && !textMode) leaveDescription();
    smart = false;
    smartMinus = false;
    if (!textMode) {
      const retained = items.filter((item) => item.kind !== 'term' || item.token.ns.toLowerCase() !== '@filename_contains');
      setItems(retained, retained.length);
    }
    draft = '@filename_contains:';
    open = true;
    active = 0;
    onDraftInput(draft);
    void tick().then(() => {
      inputRef?.focus();
      inputRef?.setSelectionRange(draft.length, draft.length);
    });
  }

  $effect(() => {
    if (embedded) return;
    const handleKeydown = (event: KeyboardEvent) => {
      const action = searchShortcutAction(event.key, event.target, hasCommandModifier(event), event.shiftKey);
      if (!action || (!enableSlashShortcut && action === 'focus-search')) return;
      if (action === 'focus-search-if-unused') {
        // `d` downloads files, which other listeners decide after this one.
        setTimeout(() => { if (!event.defaultPrevented) inputRef?.focus(); });
        return;
      }
      event.preventDefault();
      if (action === 'filename-search') beginFilenameSearch();
      else inputRef?.focus();
    };
    window.addEventListener('keydown', handleKeydown);
    return () => window.removeEventListener('keydown', handleKeydown);
  });

  $effect(() => {
    if (!open) return;
    const handleMouseDown = (event: MouseEvent) => {
      if (rootRef && !rootRef.contains(event.target as Node)) open = false;
    };
    document.addEventListener('mousedown', handleMouseDown);
    return () => document.removeEventListener('mousedown', handleMouseDown);
  });

  function isTermBoundary(char: string) {
    return /\s/.test(char) || char === '(' || char === ')' || char === '|' || char === '&';
  }

  /** The term around the caret is what completion replaces; the rest is kept. */
  function textCompletionContext(input: string, position: number): CompletionContext {
    const caretAt = Math.min(position, input.length);
    let start = caretAt;
    while (start > 0 && !isTermBoundary(input[start - 1])) start--;
    let end = caretAt;
    while (end < input.length && !isTermBoundary(input[end])) end++;
    const prefix = input.slice(0, start);
    const suffix = input.slice(end);
    const before = parseSearchQuery(prefix);
    return {
      prefix,
      fragment: input.slice(start, caretAt),
      suffix,
      tokens: conjunctionTerms([...before, ...parseSearchQuery(suffix)], before.length)
    };
  }

  function normalizeTags(tags: TagLike[], suggestions: SuggestionLike[]) {
    const seen = new Map<string, { tag: string; count?: number }>();
    for (const tag of tags) {
      const name = tag.name ?? tag.tag ?? (tag.namespace ? `${tag.namespace}:${tag.value ?? ''}` : (tag.value ?? ''));
      if (!name || name.startsWith('@')) continue;
      seen.set(name, { tag: name, count: tag.count ?? seen.get(name)?.count });
    }
    for (const suggestion of suggestions) {
      let name = suggestion.name?.trim();
      if (!name) continue;
      if (name.startsWith('-@')) name = name.slice(1);
      if (name.startsWith('@')) {
        const colon = name.indexOf(':');
        if (colon < 0 || colon === name.length - 1) continue;
      }
      seen.set(name, { tag: name, count: suggestion.count ?? seen.get(name)?.count });
    }
    return [...seen.values()].sort((a, b) => (b.count ?? 0) - (a.count ?? 0) || a.tag.localeCompare(b.tag));
  }

  function parseTag(tag: string) {
    const colon = tag.indexOf(':');
    if (colon < 0) return { ns: '', value: tag };
    return { ns: tag.slice(0, colon), value: tag.slice(colon + 1) };
  }

  function computeSuggestions(
    draftValue: string,
    currentTokens: SearchToken[],
    items: Array<{ tag: string; count?: number }>,
    metaTags: MetaTagLike[]
  ): SuggestionGroup[] {
    const tokenStrings = new Set(currentTokens.map(searchTokenToString));
    const takenPositiveTags = new Set(
      currentTokens
        .filter((token) => !token.neg)
        .map((token) => (token.ns ? `${token.ns}:${token.val}` : token.val))
    );
    const specialItems: SuggestionItem[] = specialSearchSuggestions(draftValue, [...tokenStrings], metaTags).map((item) => ({
      kind: 'special',
      ...item
    }));
    let working = draftValue.trim();
    let negPrefix = '';
    if (working.startsWith('-')) {
      negPrefix = '-';
      working = working.slice(1);
    }

    if (!working.includes(':')) {
      const result: SuggestionGroup[] = [];
      const completionItems = plainTagSuggestions(
        working,
        items.map(({ tag, count }) => ({ name: tag, count })),
        [],
        14
      )
        .filter(({ name, kind }) => kind === 'namespace' || (!takenPositiveTags.has(name) && !tokenStrings.has(`${negPrefix}${name}`)))
        .map(({ name, count, kind }) => {
          if (kind === 'namespace') {
            const ns = name.slice(0, -1);
            return {
              kind: 'namespace' as const,
              commit: `${negPrefix}${name}`,
              ns,
              val: '',
              count,
              hint: 'namespace',
              partial: true
            };
          }
          const parsed = parseTag(name);
          return {
            kind: parsed.ns ? ('tag' as const) : ('valueless' as const),
            commit: `${negPrefix}${name}`,
            ns: parsed.ns,
            val: parsed.value,
            count
          };
        });
      if (completionItems.length) result.push({ items: completionItems });
      if (specialItems.length) result.push({ items: specialItems });
      return result;
    }

    const colon = working.indexOf(':');
    const ns = working.slice(0, colon).toLowerCase();
    const valFrag = working.slice(colon + 1).toLowerCase();
    const valueCandidates = items
      .filter(({ tag }) => {
        if (takenPositiveTags.has(tag)) return false;
        const parsed = parseTag(tag);
        if (parsed.ns.toLowerCase() !== ns) return false;
        return !valFrag || parsed.value.toLowerCase().includes(valFrag);
      })
      .map(({ tag, count }) => ({ name: parseTag(tag).value, tag, count }));
    const values = rankCompletionCandidates(valueCandidates, valFrag)
      .slice(0, 12)
      .map(({ tag, count }) => {
        const parsed = parseTag(tag);
        return { kind: 'value' as const, commit: `${negPrefix}${tag}`, ns: parsed.ns, val: parsed.value, count };
      });

    const result: SuggestionGroup[] = [];
    if (values.length) result.push({ items: values });
    if (specialItems.length) result.push({ items: specialItems });
    return result;
  }

  /** Updates the token state and commits only when the effective query changed. */
  function setItems(nextItems: SearchItem[], nextCursor: number) {
    // The description is in the input, not among the items. There can only be one ranked term.
    const text = smart && draft.trim() ? description() : '';
    if (text) nextItems = nextItems.filter((item) => item.kind !== 'term' || !isSmartToken(item.token));
    items = nextItems;
    cursor = Math.max(0, Math.min(nextCursor, nextItems.length));
    clearSelection();
    const rest = searchItemsToQuery(nextItems);
    const query = text ? withSmartDescription(rest, text) : rest;
    if (query === lastSyncedValue) return;
    lastSyncedValue = query;
    onCommit(query);
  }

  /** The query including what is typed but not added yet. */
  export function currentQuery(): string {
    if (textMode) return draft.trim();
    const added = draftItems(draft);
    return added.length ? searchItemsToQuery(insertAtCursor(items, cursor, added)) : lastSyncedValue;
  }

  function resetDraft() {
    draft = '';
    open = false;
    active = 0;
    onDraftInput('');
  }

  /** A draft whose characters are literal: inside a quote, or a metatag value (filenames often contain parentheses). */
  function isLiteralDraft(input: string) {
    return insideQuote(input, input.length) || /^-?@[^:\s]*:/.test(input.trim());
  }

  /** Items the draft adds at the cursor; a duplicate of a term in the same conjunction adds nothing. */
  function draftItems(input: string): SearchItem[] {
    const text = input.trim();
    if (!text) return [];
    if (!isLiteralDraft(text)) {
      const parsed = parseSearchQuery(text);
      if (parsed.length !== 1 || parsed[0].kind !== 'term') return parsed;
    }
    const token = parseSearchToken(text);
    if (!token.ns && !token.val) return [];
    const key = searchTokenToString(token);
    if (conjunctionTerms(items, cursor).some((existing) => searchTokenToString(existing) === key)) return [];
    return [{ kind: 'term', token }];
  }

  function insertAtCursor(source: SearchItem[], at: number, added: SearchItem[]) {
    return [...source.slice(0, at), ...added, ...source.slice(at)];
  }

  function commitString(input: string) {
    if (!input.trim() || (input.trim() === '-' && applyMinus())) return;
    const added = draftItems(input);
    resetDraft();
    if (added.length) setItems(insertAtCursor(items, cursor, added), cursor + added.length);
  }

  /** A lone `-` typed before a tag or group excludes it, as it would in plain text. */
  function applyMinus(): boolean {
    if (textMode || smart || draft.trim() !== '-') return false;
    const next = excludeSearchItem(items, cursor);
    if (!next) return false;
    resetDraft();
    setItems(next, cursor);
    return true;
  }

  function handleBlur() {
    applyMinus();
    clearSelection();
  }

  function insertOperator(key: string) {
    const pending = draft.trim();
    if (selection && key === '(') {
      // Text in the selection becomes a pill inside the group.
      const added = selectedText[0] < selectedText[1] ? draftItems(pending) : [];
      const [start, end] = [itemPoint(selection[0]), itemPoint(selection[1])];
      const wrapped = wrapSearchItems(insertAtCursor(items, cursor, added), start, end + added.length);
      if (added.length) resetDraft();
      setItems(wrapped.items, wrapped.range[1]);
      return;
    }
    clearSelection();
    const negatedGroup = key === '(' && pending === '-';
    const added = negatedGroup ? [] : draftItems(pending);
    let next = insertAtCursor(items, cursor, added);
    let at = cursor + added.length;
    resetDraft();
    if (key === '(') {
      next = insertAtCursor(next, at, [{ kind: 'open', neg: negatedGroup }, { kind: 'close' }]);
      at += 1;
    } else if (key === ')') {
      const close = enclosingCloseIndex(next, at);
      if (close >= 0) at = close + 1;
    } else if (next[at - 1]?.kind !== 'or' && next[at]?.kind !== 'or') {
      next = insertAtCursor(next, at, [{ kind: 'or' }]);
      at += 1;
    }
    setItems(next, at);
  }

  function isSelected(index: number) {
    return selectedRange !== null && index >= selectedRange[0] && index < selectedRange[1];
  }

  /** The insertion point among the pills at a point of the bar. */
  function itemPoint(point: number) {
    return point <= cursor ? point : Math.max(cursor, point - (textEnd - cursor));
  }

  /** The position in the text nearest to a point of the bar. */
  function textPoint(point: number) {
    return Math.max(0, Math.min(point - textStart, draft.length));
  }

  /** The fixed and the moving end of what is selected, by this component or by the browser. */
  function selectionEnds(): [number, number] {
    if (anchor !== null && head !== null) return [anchor, head];
    const start = textStart + (inputRef?.selectionStart ?? 0);
    const end = textStart + (inputRef?.selectionEnd ?? 0);
    return inputRef?.selectionDirection === 'backward' ? [end, start] : [start, end];
  }

  /** Extends the selection to a point of the bar. */
  function selectTo(next: number, from = selectionEnds()[0]) {
    const to = Math.max(0, Math.min(next, barLength));
    const textOnly = from === to || Math.min(from, to) >= textStart && Math.max(from, to) <= textEnd;
    anchor = textOnly ? null : from;
    head = textOnly ? null : to;
    const [a, b] = [textPoint(from), textPoint(to)];
    inputRef?.setSelectionRange(Math.min(a, b), Math.max(a, b), to < from ? 'backward' : 'forward');
  }

  /** Puts the cursor at a point of the bar. Typed text stays where it is among the pills. */
  function moveTo(point: number) {
    const at = textPoint(point);
    if (!draft) cursor = itemPoint(point);
    clearSelection();
    inputRef?.setSelectionRange(at, at);
  }

  function deleteSelection() {
    const [start, end] = selectedText;
    const range = selectedRange;
    const hadText = draft !== '';
    if (minusSelected) smartMinus = false;
    draft = draft.slice(0, start) + draft.slice(end);
    if (range) {
      const [from, to] = range;
      const untouched = hadText && start === end;
      const next = untouched && to <= cursor ? cursor - (to - from) : untouched && from >= cursor ? cursor : from;
      setItems(removeSearchRange(items, from, to).items, next);
    }
    clearSelection();
    open = false;
    onDraftInput('');
    // What is typed or pasted next goes to the right place.
    flushSync();
    inputRef?.setSelectionRange(start, start);
  }

  /** Copies the pills as the text that would search for them. */
  function handleCopy(event: ClipboardEvent) {
    if (!selection || !event.clipboardData) return;
    event.preventDefault();
    const pills = selectedRange ? searchItemsToQuery(items.slice(...selectedRange)) : '';
    const text = (minusSelected ? '-' : '') + draft.slice(...selectedText);
    event.clipboardData.setData('text/plain', smart && pills ? withSmartDescription(pills, text) : [pills, text].filter(Boolean).join(' '));
    if (event.type === 'cut') deleteSelection();
  }

  function clearSelection() {
    anchor = null;
    head = null;
  }

  /** The position in the text at a horizontal position in the viewport. */
  function textPointAt(input: HTMLInputElement, x: number): number {
    const context = document.createElement('canvas').getContext('2d');
    if (!context) return 0;
    const style = getComputedStyle(input);
    context.font = style.font;
    const target = x - input.getBoundingClientRect().left - parseFloat(style.paddingLeft) + input.scrollLeft;
    for (let at = 0; at < draft.length; at++) {
      const middle = (context.measureText(draft.slice(0, at)).width + context.measureText(draft.slice(0, at + 1)).width) / 2;
      if (target < middle) return at;
    }
    return draft.length;
  }

  /** The point of the bar nearest to a viewport position, reading it like lines of text. */
  function pointAt(x: number, y: number): number {
    const parts = [...(rootRef?.querySelectorAll<HTMLElement>('[data-item-index], [data-minus], .searchbar-input') ?? [])]
      .filter((element) => element !== inputRef || draft)
      .map((element) => {
        const index = Number(element.dataset.itemIndex);
        const start = element === inputRef ? textStart : 'minus' in element.dataset ? cursor : index < cursor ? index : index + textEnd - cursor;
        return { element, start, rect: element.getBoundingClientRect() };
      });
    if (!parts.length) return 0;
    const lineDistance = (rect: DOMRect) => Math.abs(rect.top + rect.height / 2 - y);
    const nearest = Math.min(...parts.map(({ rect }) => lineDistance(rect)));
    // The parts differ a little in height, so a line is everything within a few pixels.
    const line = parts.filter(({ rect }) => lineDistance(rect) <= nearest + 8);
    for (const { element, start, rect } of line) {
      if (element === inputRef) {
        if (x <= rect.right) return start + textPointAt(inputRef, x);
      } else if (x < rect.left + rect.width / 2) return start;
    }
    const last = line[line.length - 1];
    return last.element === inputRef ? textEnd : last.start + 1;
  }

  /** Mouse down anywhere in the bar starts a selection drag; the input keeps focus. */
  function handleRootMouseDown(event: MouseEvent) {
    suppressClick = false;
    if ((textMode && !smart) || event.button !== 0) return;
    const target = event.target as HTMLElement;
    if (target.closest('.search-suggestions, .searchbar-clear, .smart-offer')) return;
    if (target !== inputRef) applyMinus();
    if (target === inputRef && draft && (touched || event.detail > 1)) {
      // The browser selects words, and has its own way of selecting by touch.
      clearSelection();
      return;
    }
    // Otherwise the browser would go on selecting in the text during a drag.
    event.preventDefault();
    inputRef?.focus();
    const point = pointAt(event.clientX, event.clientY);
    const origin = event.shiftKey ? selectionEnds()[0] : point;
    if (event.shiftKey) selectTo(point);
    // A plain click places the cursor, as in text; buttons keep their own click.
    else if (!target.closest('button')) moveTo(point);
    drag = { origin, x: event.clientX, y: event.clientY, moved: false };
    window.addEventListener('mousemove', handleDragMove);
    window.addEventListener('mouseup', handleDragEnd, { once: true });
  }

  function handleDragMove(event: MouseEvent) {
    if (!drag) return;
    if (!drag.moved && Math.hypot(event.clientX - drag.x, event.clientY - drag.y) < 4) return;
    drag.moved = true;
    selectTo(pointAt(event.clientX, event.clientY), drag.origin);
  }

  function handleDragEnd() {
    window.removeEventListener('mousemove', handleDragMove);
    suppressClick = drag?.moved ?? false;
    drag = null;
  }

  /** Both parentheses of an excluded group look excluded. */
  function isExcludedParen(index: number) {
    const item = items[items[index]?.kind === 'close' ? matchingParen(items, index) : index];
    return item?.kind === 'open' && item.neg;
  }

  function removeItem(index: number) {
    const result = removeSearchItem(items, index);
    setItems(result.items, cursor - result.removed.filter((removed) => removed < cursor).length);
  }

  function syncInputView() {
    const input = inputRef;
    if (!input || !textMode) return;
    caret = input.selectionStart ?? draft.length;
    scrollOffset = input.scrollLeft;
    // Caret-driven scrolling settles after layout; pick that up as well.
    requestAnimationFrame(() => {
      if (inputRef) scrollOffset = inputRef.scrollLeft;
    });
  }

  function placeCaret(start: number, end = start) {
    caret = start;
    void tick().then(() => {
      inputRef?.setSelectionRange(start, end);
      syncInputView();
    });
  }

  function commitPlainText(input: string, caretAt?: number) {
    const query = input.trim();
    draft = caretAt === undefined ? query : input;
    open = false;
    active = 0;
    lastSyncedValue = query;
    onDraftInput('');
    onCommit(query);
    placeCaret(caretAt ?? draft.length);
  }

  /** Applies a programmatic text edit as if the user had typed it. */
  function editText(next: string, selectionStart: number, selectionEnd = selectionStart) {
    draft = next;
    caret = selectionStart;
    const fragment = completionContext.fragment;
    open = Boolean(fragment.trim());
    active = 0;
    onDraftInput(fragment);
    placeCaret(selectionStart, selectionEnd);
  }

  function unclosedGroups(input: string) {
    let depth = 0;
    for (const lexeme of lexSearchQuery(input)) {
      if (lexeme.kind === 'open') depth++;
      else if (lexeme.kind === 'close' && depth > 0) depth--;
    }
    return depth;
  }

  /** Auto-pairs parentheses in the text input. Returns true when it handled the key. */
  function handleTextParenKey(event: KeyboardEvent): boolean {
    const input = inputRef;
    if (!input) return false;
    const text = input.value;
    const start = input.selectionStart ?? text.length;
    const end = input.selectionEnd ?? start;
    if (event.key === '(') {
      if (insideQuote(text, start)) return false;
      if (start !== end) {
        editText(`${text.slice(0, start)}(${text.slice(start, end)})${text.slice(end)}`, start + 1, end + 1);
        return true;
      }
      const next = text[start];
      if (next !== undefined && next !== ')' && next !== '|' && !/\s/.test(next)) return false;
      editText(`${text.slice(0, start)}()${text.slice(start)}`, start + 1);
      return true;
    }
    if (event.key === ')') {
      if (start !== end || text[start] !== ')' || insideQuote(text, start) || unclosedGroups(text) > 0) return false;
      placeCaret(start + 1);
      return true;
    }
    if (event.key === 'Backspace') {
      if (start !== end || start === 0 || text[start - 1] !== '(' || text[start] !== ')' || insideQuote(text, start - 1)) return false;
      editText(`${text.slice(0, start - 1)}${text.slice(start + 1)}`, start - 1);
      return true;
    }
    return false;
  }

  function selectSuggestion(item: SuggestionItem) {
    if (textMode) {
      const context = completionContext;
      const head = `${context.prefix}${item.commit}`;
      if (item.partial) {
        editText(`${head}${context.suffix}`, head.length);
        inputRef?.focus();
        return;
      }
      const separator = /^\s/.test(context.suffix) ? '' : ' ';
      commitPlainText(`${head}${separator}${context.suffix}`, head.length + 1);
      inputRef?.focus();
      return;
    }

    if (item.partial) {
      draft = item.commit;
      active = 0;
      open = true;
      onDraftInput(draft);
      inputRef?.focus();
      return;
    }
    commitString(item.commit);
  }

  function clearAll() {
    resetDraft();
    smartMinus = false;
    if (textMode) {
      caret = 0;
      lastSyncedValue = '';
      onCommit('');
      return;
    }
    setItems([], 0);
  }

  function handleInput(event: Event) {
    draft = (event.currentTarget as HTMLInputElement).value;
    clearSelection();
    if (smart && !(event as InputEvent).isComposing && /^\s*-/.test(draft)) {
      const input = event.currentTarget as HTMLInputElement;
      const typed = draft;
      const position = input.selectionStart ?? typed.length;
      setDescription(typed);
      input.value = draft;
      const at = Math.max(0, position - (typed.length - draft.length));
      input.setSelectionRange(at, at);
    }
    syncInputView();
    if (smart) return;
    const fragment = completionContext.fragment;
    open = Boolean(fragment.trim());
    active = 0;
    onDraftInput(fragment);
  }

  function handleFocus() {
    syncInputView();
    open = !smart && Boolean(completionContext.fragment.trim());
  }

  function handleRootClick() {
    if (suppressClick) {
      suppressClick = false;
      return;
    }
    inputRef?.focus();
  }

  function isCharacterKey(event: KeyboardEvent) {
    // AltGr reports Ctrl+Alt on some platforms and produces characters such as `|`.
    return !event.isComposing && !event.metaKey && (!event.ctrlKey || event.altKey);
  }

  const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);

  /**
   * Caret motion keys with their text-field modifiers: word (Ctrl, or Option on
   * Mac) and line (Cmd on Mac). Pills are the words and the bar is one line.
   */
  function pillMotion(event: KeyboardEvent): string | null {
    const { key } = event;
    if (key !== 'ArrowLeft' && key !== 'ArrowRight' && key !== 'Home' && key !== 'End') return null;
    if (event.metaKey) {
      if (!isMac || event.ctrlKey || event.altKey) return null;
      return key === 'ArrowLeft' ? 'Home' : key === 'ArrowRight' ? 'End' : key;
    }
    // Plain or word motion only (the word modifier is Ctrl, or Option on Mac). Anything
    // else, e.g. Alt+Left on Linux/Windows, stays with the browser ("back").
    const nonWordModifier = isMac ? event.ctrlKey : event.altKey;
    return nonWordModifier ? null : key;
  }

  function handleTokenNavigationKey(key: string): boolean {
    if (draft) return false;
    if (key === 'Backspace' && cursor > 0) removeItem(cursor - 1);
    else if (key === 'Delete' && cursor < items.length) removeItem(cursor);
    else if (key === 'ArrowLeft' && cursor > 0) cursor--;
    else if (key === 'ArrowRight' && cursor < items.length) cursor++;
    else if (key === 'Home' && cursor > 0) cursor = 0;
    else if (key === 'End' && cursor < items.length) cursor = items.length;
    else return false;
    return true;
  }

  /** One step from a point of the bar; words in the text are one step if `word` is set. */
  function step(from: number, direction: 1 | -1, word: boolean): number {
    const at = from - textStart;
    if (word && direction < 0 && at > 0 && at <= draft.length) return textStart + draft.slice(0, at).replace(/\S*\s*$/, '').length;
    if (word && direction > 0 && at >= 0 && at < draft.length) return from + (/^\s*\S*/.exec(draft.slice(at))?.[0].length ?? 1);
    return from + direction;
  }

  /** Shift+motion keys select and Ctrl/Cmd+A selects all, across pills and text. */
  function handleSelectionKey(event: KeyboardEvent): boolean {
    // The browser does the same if there is only text.
    if ((textMode && !smart) || barLength === draft.length) return false;
    if ((event.ctrlKey || event.metaKey) && !event.shiftKey && !event.altKey && event.key.toLowerCase() === 'a') {
      selectTo(barLength, 0);
      return true;
    }
    const motion = event.shiftKey ? pillMotion(event) : null;
    if (!motion) return false;
    const from = selectionEnds()[1];
    const back = motion === 'ArrowLeft' || motion === 'Home';
    // Within the text it is up to the browser.
    if (!selection && (back ? from > textStart : from < textEnd)) return false;
    selectTo(motion === 'Home' ? 0 : motion === 'End' ? barLength : step(from, back ? -1 : 1, event.ctrlKey || event.altKey));
    return true;
  }

  /** Keys that act on a selection of more than text. Returns true when it handled the key. */
  function handleSelectedKey(event: KeyboardEvent): boolean {
    if (!selection || event.isComposing) return false;
    if (event.key === 'Backspace' || event.key === 'Delete') {
      deleteSelection();
      return true;
    }
    const motion = event.shiftKey ? null : pillMotion(event);
    if (motion) {
      // A plain move collapses the selection to the matching edge.
      moveTo({ ArrowLeft: selection[0], Home: 0, ArrowRight: selection[1], End: barLength }[motion] ?? selection[1]);
      return true;
    }
    // Typing replaces it, except for the operators, which act on pills.
    const operator = !smart && operatorKeys.has(event.key) && !isLiteralDraft(draft);
    if (event.key.length === 1 && isCharacterKey(event) && !operator) deleteSelection();
    return false;
  }

  function handleKeydown(event: KeyboardEvent) {
    // Option+S types ß on a Mac.
    if (smartAvailable && !event.isComposing && (matchesShortcut(event, 's', { alt: true }) || matchesShortcut(event, 'ß', { alt: true }))) {
      event.preventDefault();
      if (!event.repeat) toggleSmart();
      return;
    }
    if (handleSelectionKey(event) || handleSelectedKey(event)) {
      event.preventDefault();
      return;
    }
    if (smart && !event.isComposing) {
      if (event.key === 'Enter') {
        event.preventDefault();
        commitDescription();
        return;
      }
      // Holding Backspace to clear the text must not go on with the tags.
      if (!textMode && !draft && event.repeat && event.key === 'Backspace') return;
      if (event.key === 'Backspace' && smartMinus && inputRef?.selectionStart === 0 && inputRef.selectionEnd === 0) {
        event.preventDefault();
        smartMinus = false;
        return;
      }
      // What is typed is plain text. Without any, the keys act on the pills.
      if (event.key !== 'Escape' && (textMode || draft || event.key.length === 1 && !event.ctrlKey && !event.metaKey)) return;
    }
    if (operatorKeys.has(event.key) && isCharacterKey(event)) {
      if (textMode) {
        if (handleTextParenKey(event)) event.preventDefault();
      } else if (!isLiteralDraft(draft)) {
        event.preventDefault();
        insertOperator(event.key);
      }
      return;
    }
    const leaving = event.shiftKey ? null : pillMotion(event);
    if (leaving && applyMinus()) {
      event.preventDefault();
      // The minus is now part of the item, so moving left ends up right before it.
      if (leaving !== 'ArrowLeft') handleTokenNavigationKey(leaving);
      return;
    }
    // Word-delete (Ctrl/Alt+Backspace/Delete) removes a whole pill, the same as a plain press.
    const wordDelete = (event.key === 'Backspace' || event.key === 'Delete')
      && (event.ctrlKey || event.altKey) && !event.metaKey && !event.shiftKey;
    if (wordDelete && !textMode) {
      if (handleTokenNavigationKey(event.key)) event.preventDefault();
      return;
    }
    // Word/line caret motion (Ctrl+arrows etc.) moves between pills like plain arrows.
    if (!textMode && !event.shiftKey && (event.ctrlKey || event.altKey || event.metaKey)) {
      const motion = pillMotion(event);
      if (motion) {
        if (handleTokenNavigationKey(motion)) event.preventDefault();
        return;
      }
    }
    if (!matchesShortcutModifiers(event)) return;
    const fragment = completionContext.fragment;
    if (event.key === 'ArrowDown') {
      if (!fragment.trim()) return;
      event.preventDefault();
      active = moveCompletionIndex(active, flat.length, 1);
      open = true;
      return;
    }
    if (event.key === 'ArrowUp') {
      if (!fragment.trim()) return;
      event.preventDefault();
      active = moveCompletionIndex(active, flat.length, -1);
      open = true;
      return;
    }
    if (event.key === 'Enter' || event.key === 'Tab') {
      if (open && flat[active]) {
        event.preventDefault();
        selectSuggestion(flat[active]);
      } else if (draft.trim() || (textMode && event.key === 'Enter')) {
        event.preventDefault();
        if (textMode) {
          commitPlainText(draft);
          if (event.key === 'Enter') onSubmit?.();
        } else commitString(draft);
      } else if (event.key === 'Enter' && onSubmit) {
        event.preventDefault();
        onSubmit();
      }
      return;
    }
    if (event.key === 'Escape') {
      event.preventDefault();
      open = false;
      onDraftInput('');
      if (!textMode) {
        if (smart) setDescription(smartDescription(lastSyncedValue));
        else draft = '';
      }
      clearSelection();
      if (!embedded) inputRef?.blur();
      return;
    }
    if (textMode ? event.key === 'Backspace' && handleTextParenKey(event) : handleTokenNavigationKey(event.key)) {
      event.preventDefault();
    }
  }
</script>

{#snippet itemPill(item: SearchItem, index: number)}
  {#if item.kind === 'term'}
    <span class:neg={item.token.neg} class:is-selected={isSelected(index)} class="searchbar-pill" data-item-index={index}>
      {#if item.token.neg}<span class="neg-symbol">−</span>{/if}
      {#if item.token.ns.toLowerCase() === '@similar_to'}
        {@const ids = item.token.val.split(',')}
        {#each ids.slice(0, 3) as id}<img src={`/api/v1/files/${encodeURIComponent(id)}/thumbnail`} alt="" />{/each}<span class="searchbar-similar">{ids.length > 1 ? `similar to ${ids.length} files` : 'similar files'}</span>
      {:else if item.token.ns.toLowerCase() === '@similar_to_search'}<span class="searchbar-similar">similar to</span><span class="searchbar-similar-query">{item.token.val}</span>
      {:else if smartAvailable && isSmartToken(item.token)}<button class="searchbar-pill-text" type="button" title="Edit description" onclick={(event) => { event.stopPropagation(); if (!suppressClick) editDescriptionPill(); }}><Icon name="imageSearch" size={12} />{item.token.val}</button>
      {:else}{#if item.token.ns}<span class="ns">{item.token.ns}:</span>{/if}<span>{item.token.val}</span>{/if}
      <button class="x" type="button" aria-label={`Remove ${searchTokenToString(item.token)}`} onclick={(event) => { event.stopPropagation(); if (!suppressClick) removeItem(index); }}>
        <Icon name="close" size={10} />
      </button>
    </span>
  {:else}
    {@const label = item.kind === 'or' ? 'Remove OR' : 'Remove group'}
    <button
      class={`searchbar-op searchbar-op-${item.kind}`}
      class:neg={isExcludedParen(index)}
      class:is-selected={isSelected(index)}
      type="button"
      aria-label={label}
      title={label}
      data-item-index={index}
      onclick={() => !suppressClick && removeItem(index)}
    >{#if item.kind === 'open'}{#if item.neg}<span class="neg-symbol">−</span>{/if}({:else if item.kind === 'close'}){:else}|{/if}</button>
  {/if}
{/snippet}

<!-- Pointer clicks on the shell only forward focus to the nested keyboard-focusable input. -->
<!-- svelte-ignore a11y_click_events_have_key_events -->
<div
  class="searchbar"
  class:searchbar-text={textMode}
  role="combobox"
  aria-label={textMode ? 'Search query' : 'Search tokens'}
  aria-controls={listID}
  aria-expanded={open && flat.length > 0 ? 'true' : 'false'}
  aria-haspopup="listbox"
  tabindex="-1"
  bind:this={rootRef}
  onpointerdown={(event) => (touched = event.pointerType === 'touch')}
  onmousedown={handleRootMouseDown}
  onfocusin={() => (engaged = true)}
  onfocusout={(event) => { if (!rootRef?.contains(event.relatedTarget as Node | null)) engaged = false; }}
  onclick={handleRootClick}
>
  <span class="searchbar-icon"><Icon name="search" size={15} /></span>
  {#if !textMode}
    {#each itemsBeforeCursor as item, index}{@render itemPill(item, index)}{/each}
  {/if}
  <span
    class="searchbar-field"
    class:searchbar-field-highlighted={textMode && !smart}
    class:searchbar-field-smart={smart}
    class:searchbar-field-excluded={smart && smartMinus}
    class:is-selected={minusSelected && selectedText[1] - selectedText[0] === draft.length}
    class:searchbar-field-inline={!textMode && !smart && cursor < items.length}
    class:searchbar-field-selecting={selection !== null}
    style:--draft-chars={Math.max(draft.length, 1)}
  >
    {#if smart && smartMinus}
      <span class="searchbar-size" aria-hidden="true">{draft || smartPlaceholder}</span>
      <button class="searchbar-minus" type="button" class:is-selected={minusSelected} data-minus aria-label="Remove minus" title="Least similar first. Click to remove." onclick={(event) => { event.stopPropagation(); if (!suppressClick) removeMinus(); }}>−</button>
    {/if}
    {#if textMode && !smart}
      <span class="searchbar-highlight" aria-hidden="true"
        ><span style:transform={`translateX(${-scrollOffset}px)`}
          >{#each highlight as segment}{#if segment.kind === 'text'}{segment.text}{:else}<span class={`qh-${segment.kind}`}>{segment.text}</span>{/if}{/each}</span
        ></span
      >
    {/if}
    <input
      bind:this={inputRef}
      class="searchbar-input"
      value={draft}
      placeholder={smart ? smartPlaceholder : textMode || items.length === 0 ? placeholder : ''}
      spellcheck="false"
      autocapitalize="off"
      autocomplete="off"
      aria-label={label}
      oninput={handleInput}
      onfocus={handleFocus}
      onblur={handleBlur}
      onkeydown={handleKeydown}
      oncopy={handleCopy}
      oncut={handleCopy}
      onpaste={() => selection && deleteSelection()}
      onkeyup={syncInputView}
      onclick={syncInputView}
      onselect={syncInputView}
      onscroll={syncInputView}
    />
  </span>
  {#if !textMode}
    {#each itemsAfterCursor as item, offset}{@render itemPill(item, cursor + offset)}{/each}
  {/if}
  {#if items.length > 0 || draft || smartMinus}
    <button class="searchbar-clear" type="button" aria-label="Clear search" title="Clear search" onclick={clearAll}>
      <Icon name="close" size={13} />
    </button>
  {:else if showShortcutHint}
    <span class="searchbar-shortcut g-kbd" aria-hidden="true">/</span>
  {/if}
  {#if smartAvailable}
    <button class="searchbar-smart" type="button" aria-pressed={smart} aria-label="Smart search" aria-keyshortcuts="Alt+S" title={`${smart ? 'Search by tags' : 'Search by describing a picture'} (Alt+S)`} onclick={(event) => { event.stopPropagation(); toggleSmart(); }}>
      <Icon name="imageSearch" size={14} /><span>Smart</span>
    </button>
  {/if}
  {#if smartRest}
    <button class="searchbar-rest" type="button" title="Edit tags" onclick={(event) => { event.stopPropagation(); toggleSmart(); }}>in {smartRest}</button>
  {/if}

  {#if showSmartOffer}
    <SmartSearchOffer bind:accepted={smartAccepted} onAnswer={() => inputRef?.focus()} onClose={() => { if (document.activeElement instanceof HTMLElement) document.activeElement.blur(); }} />
  {/if}

  {#if open && completionContext.fragment.trim() && flat.length > 0}
    <ul bind:this={suggestionsRef} id={listID} class="search-suggestions" role="listbox" aria-label="Search suggestions" onmousedown={(event) => event.preventDefault()}>
      {#each flat as item, flatIndex}
        <li role="presentation">
          <button
            class:is-active={flatIndex === active}
            type="button"
            role="option"
            aria-selected={flatIndex === active}
            onmouseenter={() => (active = flatIndex)}
            onclick={() => selectSuggestion(item)}
          >
            <span class="tok">
              {#if item.ns}<span class="ns">{item.ns}:</span>{/if}<span>{item.val}</span>
            </span>
            {#if item.hint}<span class="hint">{item.hint}</span>{/if}
            {#if item.count != null}<span class="count">{item.count.toLocaleString()}</span>{/if}
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .searchbar-shortcut {
    margin-left: auto;
    margin-right: 5px;
    flex: 0 0 auto;
    color: var(--text-3);
    font-size: 9px;
    pointer-events: none;
  }

  .searchbar-smart {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: 0 0 auto;
    margin: 0 -7px 0 0;
    padding: 2px 9px;
    border: 1px solid var(--border-strong);
    border-radius: 12px;
    background: transparent;
    color: var(--text-3);
    font-size: 12px;
    line-height: 1.5;
    cursor: pointer;
  }

  .searchbar-smart :global(svg) {
    display: none;
  }

  .searchbar-smart:hover {
    background: var(--surface-3);
    color: var(--text);
  }

  .searchbar-smart[aria-pressed='true'] {
    border-color: var(--accent-line);
    background: var(--accent-soft);
    color: var(--accent);
  }

  .searchbar-field-smart {
    align-items: center;
    min-width: min(100%, 220px);
    font-family: var(--font-ui);
  }

  /* An excluded description looks like an excluded pill, and is as wide as its text. */
  .searchbar-field-excluded {
    display: inline-grid;
    grid-template-columns: auto minmax(0, 1fr);
    flex: 0 1 auto;
    min-width: 0;
    /* Leaves room for the buttons on the same line. */
    max-width: calc(100% - 130px);
    box-sizing: border-box;
    height: 24px;
    padding-right: 7px;
    border: 1px solid oklch(0.70 0.18 25 / 0.4);
    border-radius: 4px;
    background: oklch(0.70 0.18 25 / 0.12);
    color: var(--danger);
  }

  .searchbar-field-excluded.is-selected {
    background: color-mix(in oklab, var(--danger) 45%, transparent);
  }

  .searchbar-field-excluded.is-selected .searchbar-minus,
  .searchbar-field-excluded.is-selected .searchbar-input::selection {
    background: transparent;
    color: var(--text);
  }

  .searchbar-size,
  .searchbar-field-excluded .searchbar-input {
    grid-area: 1 / 2;
  }

  .searchbar-size {
    overflow: hidden;
    padding-right: 2px;
    visibility: hidden;
    white-space: pre;
  }

  .searchbar-field-excluded .searchbar-input {
    width: 0;
    min-width: 100%;
    color: inherit;
  }

  .searchbar-field-excluded:not(.is-selected) .searchbar-input::selection {
    background: color-mix(in oklab, var(--danger) 45%, transparent);
    color: var(--text);
  }

  .searchbar-minus {
    grid-area: 1 / 1;
    align-self: stretch;
    padding: 0 4px 0 7px;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    font-family: var(--font-mono);
    line-height: 1;
    cursor: pointer;
  }

  .is-selected .searchbar-minus,
  .searchbar-minus:hover {
    color: var(--text);
  }

  .searchbar-field-excluded:not(.is-selected) .searchbar-minus.is-selected {
    background: color-mix(in oklab, var(--danger) 45%, transparent);
    color: var(--text);
  }

  .searchbar-pill img {
    width: 18px;
    height: 18px;
    margin-left: -4px;
    border-radius: 2px;
    object-fit: cover;
  }

  .searchbar-similar {
    font-family: var(--font-ui);
    font-weight: 400;
  }

  .searchbar-pill img + img {
    margin-left: 0;
  }

  .searchbar-similar-query {
    overflow: hidden;
    max-width: min(40vw, 320px);
    text-overflow: ellipsis;
  }

  .searchbar-pill-text {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    max-width: min(50vw, 420px);
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    font-family: var(--font-ui);
    cursor: pointer;
  }

  .searchbar-rest {
    flex: 1 0 100%;
    overflow: hidden;
    padding: 0;
    border: 0;
    background: none;
    color: var(--text-3);
    font-size: 11px;
    text-align: left;
    text-overflow: ellipsis;
    white-space: nowrap;
    cursor: pointer;
  }

  .searchbar-rest:hover {
    color: var(--text);
  }

  :global(.gooru-theme-booru-style) .searchbar-field-smart {
    min-width: 100px;
  }

  :global(.gooru-theme-booru-style) .searchbar-field-excluded {
    max-width: calc(100% - 82px);
    border-radius: 0;
  }

  :global(.gooru-theme-booru-style) .searchbar-smart {
    margin-right: -4px;
    padding: 1px 4px;
    border-radius: 0;
  }

  :global(.gooru-theme-booru-style) .searchbar-smart span {
    display: none;
  }

  :global(.gooru-theme-booru-style) .searchbar-smart :global(svg) {
    display: block;
  }

  @media (max-width: 700px) {
    .searchbar-field-excluded {
      max-width: calc(100% - 90px);
    }

    .searchbar-smart span {
      display: none;
    }

    .searchbar-smart :global(svg) {
      display: block;
    }

    .searchbar-smart {
      padding-inline: 7px;
    }
  }
</style>
