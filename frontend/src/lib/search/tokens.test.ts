import { describe, expect, it } from 'vitest';
import {
  smartOrder,
  excludeSearchItem,
  appendQueryTerm,
  balancedRange,
  conjunctionTerms,
  enclosingCloseIndex,
  highlightSearchQuery,
  insideQuote,
  matchingParen,
  parseSearchQuery,
  removeSearchItem,
  removeSearchRange,
  searchItemsToQuery,
  searchTokenToString,
  hasSmartTerm,
  canFindSimilarToSearch,
  similarTo,
  similarToFiles,
  similarToSearch,
  smartDescription,
  withSmartDescription,
  topLevelTerms,
  wrapSearchItems,
  type SearchItem
} from './tokens';

const term = (body: string, neg = false): SearchItem => {
  const colon = body.indexOf(':');
  return {
    kind: 'term',
    token: colon < 0 ? { ns: '', val: body, neg } : { ns: body.slice(0, colon), val: body.slice(colon + 1), neg }
  };
};
const open = (neg = false): SearchItem => ({ kind: 'open', neg });
const close: SearchItem = { kind: 'close' };
const or: SearchItem = { kind: 'or' };

describe('parseSearchQuery', () => {
  it('parses AND, NOT, OR and groups', () => {
    expect(parseSearchQuery('(photo | video) -work rating:5')).toEqual([
      open(), term('photo'), or, term('video'), close, term('work', true), term('rating:5')
    ]);
  });

  it('does not need spaces around operators', () => {
    expect(parseSearchQuery('-(a|b)c')).toEqual([open(true), term('a'), or, term('b'), close, term('c')]);
  });

  it('accepts the server shorthand: or, and, &, not, !', () => {
    expect(parseSearchQuery('a OR b and c & d not e !f')).toEqual([
      term('a'), or, term('b'), term('c'), term('d'), term('e', true), term('f', true)
    ]);
  });

  it('treats keywords without surrounding spaces as tags, like the server', () => {
    expect(parseSearchQuery('or(a)')).toEqual([term('or'), open(), term('a'), close]);
  });

  it('keeps hyphens inside tags and operators inside quotes literal', () => {
    expect(parseSearchQuery('version-1.0 "@filename_contains:a (1) | b"')).toEqual([
      term('version-1.0'), term('@filename_contains:a (1) | b')
    ]);
  });
});

describe('searchItemsToQuery', () => {
  it.each([
    'photo',
    '(photo | video) -work',
    '-(a | b) c',
    'a | b c | (d -(e | f))',
    '"@filename_contains:summer trip" -"or"',
    'location:* ext:jpg'
  ])('round-trips %s', (query) => {
    expect(searchItemsToQuery(parseSearchQuery(query))).toBe(query);
  });

  it('drops incomplete structure from editing', () => {
    expect(searchItemsToQuery([open(), close])).toBe('');
    expect(searchItemsToQuery([term('a'), open(), close])).toBe('a');
    expect(searchItemsToQuery([term('a'), or])).toBe('a');
    expect(searchItemsToQuery([or, term('a'), or, or, term('b')])).toBe('a | b');
    expect(searchItemsToQuery([open(), term('a'), or, close, term('b')])).toBe('(a) b');
    expect(searchItemsToQuery([open(), term('a'), or, term('b')])).toBe('(a | b)');
    expect(searchItemsToQuery([close, term('a')])).toBe('a');
  });

  it('quotes terms the server lexer would not read as one tag', () => {
    expect(searchTokenToString({ ns: '', val: 'a(b)', neg: false })).toBe('"a(b)"');
    expect(searchTokenToString({ ns: '', val: 'x|y', neg: true })).toBe('-"x|y"');
    expect(searchTokenToString({ ns: '', val: 'OR', neg: false })).toBe('"OR"');
    expect(searchTokenToString({ ns: 'c', val: '++', neg: false })).toBe('"c:++"');
    expect(searchTokenToString({ ns: 'ext', val: 'jpg', neg: false })).toBe('ext:jpg');
  });
});

describe('item helpers', () => {
  const items = parseSearchQuery('a (b | c (d)) e');
  // 0:a 1:( 2:b 3:| 4:c 5:( 6:d 7:) 8:) 9:e

  it('matches parentheses in both directions', () => {
    expect(matchingParen(items, 1)).toBe(8);
    expect(matchingParen(items, 8)).toBe(1);
    expect(matchingParen(items, 7)).toBe(5);
    expect(matchingParen(items, 0)).toBe(-1);
  });

  it('finds the close of the enclosing group', () => {
    expect(enclosingCloseIndex(items, 3)).toBe(8);
    expect(enclosingCloseIndex(items, 6)).toBe(7);
    expect(enclosingCloseIndex(items, 9)).toBe(-1);
  });

  it('collects only terms AND-ed with the insertion point', () => {
    const values = (index: number) => conjunctionTerms(items, index).map((token) => token.val);
    expect(values(10)).toEqual(['e', 'a']);
    expect(values(5)).toEqual(['c']);
    expect(values(3)).toEqual(['b']);
  });

  it('grows a range to keep parentheses balanced', () => {
    expect(balancedRange(items, 0, 3)).toEqual([0, 9]);
    expect(balancedRange(items, 6, 9)).toEqual([1, 9]);
    expect(balancedRange(items, 2, 5)).toEqual([2, 5]);
    expect(balancedRange(items, 9, 0)).toEqual([0, 9]);
  });

  it('wraps a range in a group', () => {
    const wrapped = wrapSearchItems(parseSearchQuery('a b c'), 1, 3);
    expect(searchItemsToQuery(wrapped.items)).toBe('a (b c)');
    expect(wrapped.range).toEqual([1, 5]);
    expect(searchItemsToQuery(wrapSearchItems(items, 4, 6).items)).toBe('a (b | (c (d))) e');
  });

  it('removes a range together with partners of its parentheses', () => {
    const result = removeSearchRange(items, 3, 6);
    expect(searchItemsToQuery(result.items)).toBe('a (b) e');
    expect(result.cursor).toBe(3);
  });

  it('removes a parenthesis together with its partner', () => {
    const result = removeSearchItem(items, 8);
    expect(result.removed).toEqual([1, 8]);
    expect(searchItemsToQuery(result.items)).toBe('a b | c (d) e');
  });
});

describe('excludeSearchItem', () => {
  const exclude = (query: string, index: number) => {
    const items = excludeSearchItem(parseSearchQuery(query), index);
    return items && searchItemsToQuery(items);
  };

  it('excludes the tag or group at the index', () => {
    expect(exclude('a b', 1)).toBe('a -b');
    expect(exclude('a (b | c)', 1)).toBe('a -(b | c)');
    expect(exclude('a -b', 1)).toBe('a -b');
  });

  it('leaves everything else alone', () => {
    expect(exclude('a', 1)).toBeNull();
    expect(exclude('a | b', 1)).toBeNull();
    expect(exclude('(a b)', 3)).toBeNull();
  });
});

describe('topLevelTerms and appendQueryTerm', () => {
  it('splits top-level conjunctions and keeps groups intact', () => {
    expect(topLevelTerms('a -(b | c) not d type:photo')).toEqual(['a', '-(b | c)', 'not d', 'type:photo']);
    expect(topLevelTerms('a | b')).toBeNull();
    expect(topLevelTerms('a or b')).toBeNull();
  });

  it('groups a top-level OR before AND-ing a term', () => {
    expect(appendQueryTerm('a | b', 'type:photo')).toBe('(a | b) type:photo');
    expect(appendQueryTerm('(a | b) c', 'type:photo')).toBe('(a | b) c type:photo');
    expect(appendQueryTerm('  ', 'type:photo')).toBe('type:photo');
  });
});

describe('highlightSearchQuery', () => {
  it('reproduces the text and marks operators, negation and unmatched parentheses', () => {
    const query = '(a | -b) or c)';
    const segments = highlightSearchQuery(query);
    expect(segments.map((segment) => segment.text).join('')).toBe(query);
    expect(segments).toEqual([
      { text: '(', kind: 'op' },
      { text: 'a ', kind: 'text' },
      { text: '|', kind: 'op' },
      { text: ' ', kind: 'text' },
      { text: '-', kind: 'neg' },
      { text: 'b', kind: 'text' },
      { text: ')', kind: 'op' },
      { text: ' ', kind: 'text' },
      { text: 'or', kind: 'op' },
      { text: ' c', kind: 'text' },
      { text: ')', kind: 'unmatched' }
    ]);
  });
});

describe('insideQuote', () => {
  it('tracks quotes and escapes', () => {
    expect(insideQuote('"a (', 4)).toBe(true);
    expect(insideQuote('"a" (', 5)).toBe(false);
    expect(insideQuote('"a\\" (', 6)).toBe(true);
  });
});

describe('smart search terms', () => {
  it('replaces the description and keeps the filters', () => {
    const query = withSmartDescription('type:photo', ' red (old) car "x" ');
    expect(query).toBe('type:photo "@smart:red (old) car \\"x\\""');
    expect(smartDescription(query)).toBe('red (old) car "x"');
    expect(withSmartDescription(query, 'cat')).toBe('type:photo @smart:cat');
    expect(withSmartDescription(query, '')).toBe('type:photo');
  });

  it('groups alternatives and replaces a file to compare with', () => {
    expect(withSmartDescription('a | b', 'cat')).toBe('(a | b) @smart:cat');
    expect(withSmartDescription(`${similarTo('file_1')} a`, 'cat')).toBe('a @smart:cat');
  });

  it('keeps the minus of an excluded description', () => {
    expect(withSmartDescription('a', '-red car')).toBe('a -"@smart:red car"');
    expect(smartDescription('a -"@smart:red car"')).toBe('-red car');
    expect(withSmartDescription('a', '-')).toBe('a');
    expect(searchItemsToQuery(parseSearchQuery('a "@smart:-red car"'))).toBe('a -"@smart:red car"');
    expect(smartDescription('-@smart:-car')).toBe('car');
    expect([smartOrder('@smart:cat'), smartOrder('-@smart:cat'), smartOrder('cat')]).toEqual(['best', 'least', null]);
  });

  it('compares with several files or with the results of a query', () => {
    expect(similarToFiles(['a', 'b'])).toBe('"@similar_to:a,b"');
    const many = similarToFiles(Array.from({ length: 120 }, (_, index) => `f${index}`)).slice(1, -1).split(':')[1].split(',');
    expect([many.length, new Set(many).size, many[0], many.at(-1)]).toEqual([50, 50, 'f0', 'f117']);
    expect(similarToSearch('car')).toBe('@similar_to_search:car -car');
    expect(similarToSearch('-car')).toBe('@similar_to_search:-car car');
    expect(similarToSearch('car "@saved:my cars"')).toBe('"@similar_to_search:car \\"@saved:my cars\\"" -(car "@saved:my cars")');
    expect(smartOrder(similarToSearch('a | b'))).toBe('best');
    expect(['', '*', '@smart:cat', 'car'].map(canFindSimilarToSearch)).toEqual([false, false, false, true]);
  });

  it('recognizes ranked queries', () => {
    expect(hasSmartTerm(similarTo('file_1'))).toBe(true);
    expect(hasSmartTerm('@tagged smart:cat')).toBe(false);
  });
});
