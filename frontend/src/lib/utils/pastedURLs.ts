function isWebURL(value: string): boolean {
  if (!/^https?:\/\//i.test(value)) return false;
  return URL.canParse(value);
}

/** Splits text into web links and everything that is not one. */
export function parseURLs(text: string): { urls: string[]; invalid: string[] } {
  const parts = Array.from(new Set(text.split(/\s+/).filter(Boolean)));
  return { urls: parts.filter(isWebURL), invalid: parts.filter((part) => !isWebURL(part)) };
}

/** The links in pasted text, or none if it holds anything else. */
export function pastedURLs(text: string | null | undefined): string[] {
  const { urls, invalid } = parseURLs(text ?? '');
  return invalid.length ? [] : urls;
}
