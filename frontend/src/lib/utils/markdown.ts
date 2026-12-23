import DOMPurify from 'dompurify';
import { Marked } from 'marked';

function escapeHTML(value: string) {
  return value.replace(/[&<>"]/g, (character) => `&#${character.charCodeAt(0)};`);
}

const marked = new Marked({
  gfm: true,
  walkTokens(token) {
    // A picture that is itself a link keeps where it leads, and shows its description.
    if (token.type !== 'link' || !token.tokens) return;
    token.tokens = token.tokens.map((child) => (
      child.type === 'image' ? { type: 'text', raw: child.raw, text: child.text || child.href } : child
    ));
  },
  renderer: {
    // Loading a picture would tell its site that the file was opened.
    image: ({ href, text }) => `<a href="${escapeHTML(href)}">${escapeHTML(text || href)}</a>`,
    checkbox: ({ checked }) => (checked ? '☑ ' : '☐ ')
  }
});

const allowedTags = [
  'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'p', 'br', 'hr', 'blockquote', 'pre', 'code', 'kbd',
  'ul', 'ol', 'li', 'dl', 'dt', 'dd', 'em', 'strong', 'b', 'i', 'u', 's', 'del', 'ins', 'mark', 'sub', 'sup',
  'a', 'table', 'thead', 'tbody', 'tfoot', 'tr', 'th', 'td', 'details', 'summary'
];

/** Formats untrusted Markdown. The result only has text formatting and links to other sites. */
export function renderMarkdown(source: string): DocumentFragment {
  const fragment: DocumentFragment = DOMPurify.sanitize(marked.parse(source, { async: false }), {
    ALLOWED_TAGS: allowedTags,
    ALLOWED_ATTR: ['href', 'title', 'align', 'start', 'open'],
    ALLOW_DATA_ATTR: false,
    ALLOW_ARIA_ATTR: false,
    // The other attributes are not addresses and must not be checked as such.
    ADD_URI_SAFE_ATTR: ['title', 'align', 'start', 'open'],
    ALLOWED_URI_REGEXP: /^(?:https?:\/\/|mailto:)/i,
    RETURN_DOM_FRAGMENT: true
  })!;
  for (const link of fragment.querySelectorAll('a')) {
    link.target = '_blank';
    link.rel = 'noopener noreferrer';
  }
  return fragment;
}
