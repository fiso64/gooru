export interface SearchToken {
  ns: string;
  val: string;
  neg: boolean;
}

/**
 * One element of a structured search query, in source order. Groups are kept
 * flat (`open` … `close`) so the search bar can place its input anywhere
 * between them.
 */
export type SearchItem =
  | { kind: 'term'; token: SearchToken }
  | { kind: 'open'; neg: boolean }
  | { kind: 'close' }
  | { kind: 'or' };

export type SearchLexemeKind = 'space' | 'open' | 'close' | 'or' | 'and' | 'not' | 'quoted' | 'word';

export interface SearchLexeme {
  kind: SearchLexemeKind;
  start: number;
  end: number;
}

// Mirrors the server lexer's bare Tag pattern (internal/query/parser.go). Any
// other term body is quoted so it reaches the parser as a literal.
const bareTagPattern = /^(?:@[a-zA-Z0-9_]+(?::[a-zA-Z0-9_./\\:*-]+)?|[a-zA-Z0-9_./\\][a-zA-Z0-9_./\\:*-]*)$/;
const keywordPattern = /^(?:or|and|not)$/i;

function isSpace(char: string | undefined): boolean {
  return char !== undefined && /\s/.test(char);
}

function isWordBoundary(char: string): boolean {
  return isSpace(char) || char === '(' || char === ')' || char === '|' || char === '"' || char === '&';
}

function unquoteSearchToken(value: string): string {
  if (value.length < 2 || !value.startsWith('"') || !value.endsWith('"')) return value;
  return value.slice(1, -1).replace(/\\([\\"])/g, '$1');
}

function quoteSearchToken(value: string): string {
  if (bareTagPattern.test(value) && !keywordPattern.test(value)) return value;
  return `"${value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}"`;
}

function tokenFromBody(body: string, neg: boolean): SearchToken {
  const colon = body.indexOf(':');
  if (colon === -1) return { ns: '', val: body, neg };
  const ns = body.slice(0, colon);
  const val = body.slice(colon + 1);
  // `@smart:-car` is another way to write `-@smart:car`.
  const inner = ns.toLowerCase() === '@smart' ? /^\s*-\s*(.+)$/s.exec(val) : null;
  return inner ? { ns, val: inner[1], neg: !neg } : { ns, val, neg };
}

export function parseSearchToken(input: string): SearchToken {
  let value = input.trim();
  let neg = false;
  if (value.startsWith('-')) {
    neg = true;
    value = value.slice(1);
  }
  return tokenFromBody(unquoteSearchToken(value), neg);
}

export function searchTokenToString(token: SearchToken): string {
  const body = token.ns ? `${token.ns}:${token.val}` : token.val;
  return `${token.neg ? '-' : ''}${quoteSearchToken(body)}`;
}

/**
 * Splits a query into lexemes the way the server does after its shorthand
 * normalization: `&` and spaced `and` are AND, spaced `or` is OR, `-`, `!` and
 * `not ` negate, and quoted strings are literals.
 */
export function lexSearchQuery(query: string): SearchLexeme[] {
  const lexemes: SearchLexeme[] = [];
  const length = query.length;
  let index = 0;
  while (index < length) {
    const start = index;
    const char = query[index];
    if (isSpace(char)) {
      while (index < length && isSpace(query[index])) index++;
      lexemes.push({ kind: 'space', start, end: index });
      continue;
    }
    if (char === '"') {
      index++;
      while (index < length) {
        if (query[index] === '\\') {
          index += 2;
          continue;
        }
        if (query[index++] === '"') break;
      }
      lexemes.push({ kind: 'quoted', start, end: Math.min(index, length) });
      continue;
    }
    if (char === '(' || char === ')' || char === '|' || char === '&' || char === '-' || char === '!') {
      index++;
      const kind = char === '(' ? 'open' : char === ')' ? 'close' : char === '|' ? 'or' : char === '&' ? 'and' : 'not';
      lexemes.push({ kind, start, end: index });
      continue;
    }
    while (index < length && !isWordBoundary(query[index])) index++;
    const word = query.slice(start, index).toLowerCase();
    const spacedBefore = isSpace(query[start - 1]);
    const spacedAfter = isSpace(query[index]);
    let kind: SearchLexemeKind = 'word';
    if (word === 'or' && spacedBefore && spacedAfter) kind = 'or';
    else if (word === 'and' && spacedBefore && spacedAfter) kind = 'and';
    else if (word === 'not' && spacedAfter) kind = 'not';
    lexemes.push({ kind, start, end: index });
  }
  return lexemes;
}

export function parseSearchQuery(query: string): SearchItem[] {
  const items: SearchItem[] = [];
  let neg = false;
  for (const lexeme of lexSearchQuery(query)) {
    switch (lexeme.kind) {
      case 'space':
      case 'and':
        continue;
      case 'not':
        neg = true;
        continue;
      case 'open':
        items.push({ kind: 'open', neg });
        break;
      case 'close':
        items.push({ kind: 'close' });
        break;
      case 'or':
        items.push({ kind: 'or' });
        break;
      default: {
        const raw = query.slice(lexeme.start, lexeme.end);
        const body = lexeme.kind === 'quoted' ? unquoteSearchToken(raw) : raw.replace(/!/g, '-');
        const token = tokenFromBody(body, neg);
        if (token.ns || token.val) items.push({ kind: 'term', token });
      }
    }
    neg = false;
  }
  return items;
}

/**
 * Serializes items into a query the server accepts. Incomplete structure the
 * search bar may hold while editing (empty groups, dangling `|`, unclosed or
 * stray parentheses) is dropped or closed so it never reaches the server.
 */
export function searchItemsToQuery(items: SearchItem[]): string {
  let position = 0;
  const render = (depth: number): string => {
    const branches: string[] = [];
    let factors: string[] = [];
    while (position < items.length) {
      const item = items[position++];
      if (item.kind === 'close') {
        if (depth > 0) break;
        continue;
      }
      if (item.kind === 'or') {
        if (factors.length) branches.push(factors.join(' '));
        factors = [];
        continue;
      }
      if (item.kind === 'open') {
        const inner = render(depth + 1);
        if (inner) factors.push(`${item.neg ? '-' : ''}(${inner})`);
        continue;
      }
      factors.push(searchTokenToString(item.token));
    }
    if (factors.length) branches.push(factors.join(' '));
    return branches.join(' | ');
  };
  return render(0);
}

/** Index of the parenthesis matching the one at `index`, or -1. */
export function matchingParen(items: SearchItem[], index: number): number {
  const kind = items[index]?.kind;
  if (kind !== 'open' && kind !== 'close') return -1;
  const step = kind === 'open' ? 1 : -1;
  let depth = 0;
  for (let i = index; i >= 0 && i < items.length; i += step) {
    const current = items[i].kind;
    if (current === kind) depth++;
    else if (current === 'open' || current === 'close') {
      depth--;
      if (depth === 0) return i;
    }
  }
  return -1;
}

/** Index of the `close` ending the group that contains insertion point `index`, or -1. */
export function enclosingCloseIndex(items: SearchItem[], index: number): number {
  let depth = 0;
  for (let i = index; i < items.length; i++) {
    const kind = items[i].kind;
    if (kind === 'open') depth++;
    else if (kind === 'close') {
      if (depth === 0) return i;
      depth--;
    }
  }
  return -1;
}

/**
 * Terms AND-ed directly with insertion point `index`: same group, same OR
 * branch, not inside nested groups.
 */
export function conjunctionTerms(items: SearchItem[], index: number): SearchToken[] {
  const terms: SearchToken[] = [];
  const scan = (from: number, step: 1 | -1) => {
    const enter = step === 1 ? 'open' : 'close';
    let depth = 0;
    for (let i = from; i >= 0 && i < items.length; i += step) {
      const item = items[i];
      if (item.kind === enter) depth++;
      else if (item.kind === 'open' || item.kind === 'close') {
        if (depth === 0) return;
        depth--;
      } else if (depth === 0) {
        if (item.kind === 'or') return;
        terms.push(item.token);
      }
    }
  };
  scan(index - 1, -1);
  scan(index, 1);
  return terms;
}

/** Excludes the term or group starting at `index`; null when nothing there can be excluded. */
export function excludeSearchItem(items: SearchItem[], index: number): SearchItem[] | null {
  const item = items[index];
  let excluded: SearchItem;
  if (item?.kind === 'open') excluded = { ...item, neg: true };
  else if (item?.kind === 'term') excluded = { ...item, token: { ...item.token, neg: true } };
  else return null;
  return items.map((current, i) => (i === index ? excluded : current));
}

/** Removes the item at `index`, and its partner when it is a parenthesis. */
export function removeSearchItem(items: SearchItem[], index: number): { items: SearchItem[]; removed: number[] } {
  const partner = matchingParen(items, index);
  const removed = partner < 0 ? [index] : [Math.min(index, partner), Math.max(index, partner)];
  return { items: items.filter((_, i) => !removed.includes(i)), removed };
}

/**
 * Grows the item range [start, end) until every parenthesis inside it has its
 * partner inside too, so wrapping or deleting the range keeps groups balanced.
 */
export function balancedRange(items: SearchItem[], start: number, end: number): [number, number] {
  let from = Math.max(0, Math.min(start, end));
  let to = Math.min(items.length, Math.max(start, end));
  for (let changed = true; changed; ) {
    changed = false;
    for (let i = from; i < to; i++) {
      const partner = matchingParen(items, i);
      if (partner < 0) continue;
      if (partner < from) {
        from = partner;
        changed = true;
      } else if (partner >= to) {
        to = partner + 1;
        changed = true;
      }
    }
  }
  return [from, to];
}

/** Wraps the balanced item range [start, end) in a group; returns the range now covered by the group. */
export function wrapSearchItems(items: SearchItem[], start: number, end: number): { items: SearchItem[]; range: [number, number] } {
  const [from, to] = balancedRange(items, start, end);
  return {
    items: [...items.slice(0, from), { kind: 'open', neg: false }, ...items.slice(from, to), { kind: 'close' }, ...items.slice(to)],
    range: [from, to + 2]
  };
}

/** Removes the balanced item range [start, end); returns where the cursor belongs afterwards. */
export function removeSearchRange(items: SearchItem[], start: number, end: number): { items: SearchItem[]; cursor: number } {
  const [from, to] = balancedRange(items, start, end);
  return { items: [...items.slice(0, from), ...items.slice(to)], cursor: from };
}

/**
 * Source text of each top-level AND-ed term, or null when the query has a
 * top-level OR (or is malformed), so no top-level term filters all results.
 */
export function topLevelTerms(query: string): string[] | null {
  const terms: string[] = [];
  let depth = 0;
  let start = -1;
  let end = -1;
  let pendingNeg = false;
  for (const lexeme of lexSearchQuery(query)) {
    if (depth > 0) {
      if (lexeme.kind === 'open') depth++;
      else if (lexeme.kind === 'close') depth--;
      end = lexeme.end;
      continue;
    }
    if (lexeme.kind === 'space' || lexeme.kind === 'and') continue;
    if (lexeme.kind === 'or' || lexeme.kind === 'close') return null;
    if (!pendingNeg) {
      if (start >= 0) terms.push(query.slice(start, end));
      start = lexeme.start;
    }
    pendingNeg = lexeme.kind === 'not';
    if (lexeme.kind === 'open') depth = 1;
    end = lexeme.end;
  }
  if (start >= 0) terms.push(query.slice(start, end));
  return terms;
}

/** A term that ranks files by what they show; a query has at most one. */
export function isSmartToken(token: SearchToken): boolean {
  const ns = token.ns.toLowerCase();
  return ns === '@smart' || ns === '@similar_to' || ns === '@similar_to_search';
}

export function similarTo(fileID: string): string {
  return searchTokenToString({ ns: '@similar_to', val: fileID, neg: false });
}

// What many files have in common hardly changes with more of them, but the address gets longer.
const maxSimilarFiles = 50;

/** Files that look like what the given ones have in common. */
export function similarToFiles(fileIDs: string[]): string {
  const step = Math.max(1, fileIDs.length / maxSimilarFiles);
  const some = Array.from({ length: Math.min(fileIDs.length, maxSimilarFiles) }, (_, index) => fileIDs[Math.floor(index * step)]);
  return similarTo(some.join(','));
}

/** Files that look like the results of a query, without these results. */
export function similarToSearch(query: string): string {
  const [item, ...more] = parseSearchQuery(query);
  const excluded = item?.kind === 'term' && more.length === 0
    ? searchTokenToString({ ...item.token, neg: !item.token.neg })
    : `-(${query})`;
  return `${searchTokenToString({ ns: '@similar_to_search', val: query, neg: false })} ${excluded}`;
}

/** Whether a query says enough to look for files like its results. */
export function canFindSimilarToSearch(query: string): boolean {
  return Boolean(query.trim()) && query.trim() !== '*' && !hasSmartTerm(query);
}

/** How the results of a query are ranked, or null if they are sorted. An excluded term ranks backwards. */
export function smartOrder(query: string): 'best' | 'least' | null {
  if (!query.includes('@')) return null;
  const item = parseSearchQuery(query).find((item) => item.kind === 'term' && isSmartToken(item.token));
  return item?.kind !== 'term' ? null : item.token.neg ? 'least' : 'best';
}

export function hasSmartTerm(query: string): boolean {
  return smartOrder(query) !== null;
}

/** What the query describes, or '' if it has no description. A leading `-` asks for the least similar. */
export function smartDescription(query: string): string {
  const item = parseSearchQuery(query).find((item) => item.kind === 'term' && item.token.ns.toLowerCase() === '@smart');
  return item?.kind === 'term' ? `${item.token.neg ? '-' : ''}${item.token.val}` : '';
}

/** The query with its description replaced, or removed if `description` is empty. */
export function withSmartDescription(query: string, description: string): string {
  const rest = searchItemsToQuery(parseSearchQuery(query).filter((item) => item.kind !== 'term' || !isSmartToken(item.token)));
  const neg = description.trim().startsWith('-');
  const text = description.trim().replace(/^-\s*/, '');
  return text ? appendQueryTerm(rest, searchTokenToString({ ns: '@smart', val: text, neg })) : rest;
}

/** AND-s `term` onto `query`, grouping a top-level OR so precedence is kept. */
export function appendQueryTerm(query: string, term: string): string {
  const base = query.trim();
  if (!base) return term;
  return topLevelTerms(base) === null ? `(${base}) ${term}` : `${base} ${term}`;
}

export type SearchHighlightKind = 'text' | 'op' | 'neg' | 'unmatched';

export interface SearchHighlightSegment {
  text: string;
  kind: SearchHighlightKind;
}

/** Splits raw query text into styled segments; concatenated they equal `query`. */
export function highlightSearchQuery(query: string): SearchHighlightSegment[] {
  const lexemes = lexSearchQuery(query);
  const kinds: SearchHighlightKind[] = lexemes.map((lexeme) => {
    if (lexeme.kind === 'open' || lexeme.kind === 'close' || lexeme.kind === 'or' || lexeme.kind === 'and') return 'op';
    if (lexeme.kind === 'not') return 'neg';
    return 'text';
  });
  const openStack: number[] = [];
  lexemes.forEach((lexeme, index) => {
    if (lexeme.kind === 'open') openStack.push(index);
    else if (lexeme.kind === 'close' && openStack.pop() === undefined) kinds[index] = 'unmatched';
  });
  for (const index of openStack) kinds[index] = 'unmatched';

  const segments: SearchHighlightSegment[] = [];
  lexemes.forEach((lexeme, index) => {
    const text = query.slice(lexeme.start, lexeme.end);
    const last = segments[segments.length - 1];
    if (last && last.kind === kinds[index]) last.text += text;
    else segments.push({ text, kind: kinds[index] });
  });
  return segments;
}

/** True when `position` in `text` lies inside an open double-quoted string. */
export function insideQuote(text: string, position: number): boolean {
  let quoted = false;
  for (let i = 0; i < position && i < text.length; i++) {
    if (text[i] === '\\' && quoted) i++;
    else if (text[i] === '"') quoted = !quoted;
  }
  return quoted;
}
