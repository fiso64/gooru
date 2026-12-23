<script lang="ts">
  let { content } = $props<{ content: DocumentFragment }>();
</script>

<div class="markdown" {@attach (node) => node.replaceChildren(content)}></div>

<style>
  .markdown :global(> :first-child) { margin-top: 0; }
  .markdown :global(> :last-child) { margin-bottom: 0; }
  .markdown :global(:is(p, ul, ol, dl, blockquote, pre, table, details)) { margin: 0 0 16px; }
  .markdown :global(:is(h1, h2, h3, h4, h5, h6)) { margin: 32px 0 12px; font-weight: 600; line-height: 1.25; }
  .markdown :global(h1) { font-size: 28px; }
  .markdown :global(h2) { font-size: 21px; }
  .markdown :global(h3) { font-size: 17px; }
  .markdown :global(:is(h4, h5, h6)) { font-size: 15px; }
  .markdown :global(:is(ul, ol)) { padding-left: 24px; }
  .markdown :global(li > :is(ul, ol)) { margin-bottom: 0; }
  .markdown :global(li + li) { margin-top: 4px; }
  .markdown :global(a) { color: var(--accent); text-underline-offset: 2px; }
  .markdown :global(hr) { height: 1px; margin: 28px 0; border: 0; background: var(--border); }
  .markdown :global(blockquote) { padding-left: 16px; border-left: 3px solid var(--border-strong); color: var(--text-2); }
  .markdown :global(:is(code, kbd)) { padding: 2px 5px; border-radius: 4px; background: color-mix(in oklab, var(--text) 8%, transparent); font: 0.88em var(--font-mono); }
  .markdown :global(pre) { padding: 14px 16px; border-radius: var(--r-2); background: color-mix(in oklab, var(--text) 8%, transparent); overflow-x: auto; font: 13px/1.55 var(--font-mono); overflow-wrap: normal; }
  .markdown :global(pre code) { padding: 0; background: none; font-size: inherit; }
  .markdown :global(table) { display: block; max-width: 100%; overflow-x: auto; border-collapse: collapse; overflow-wrap: normal; }
  .markdown :global(:is(th, td)) { padding: 7px 12px; border: 1px solid var(--border); text-align: left; vertical-align: top; }
  .markdown :global(th) { font-weight: 600; background: color-mix(in oklab, var(--text) 8%, transparent); }
</style>
