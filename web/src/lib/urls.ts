/**
 * Extract links from free-form pasted text. Supports multiple URLs separated by
 * newlines, spaces, commas, or pasted inside a message.
 */
export function extractUrls(input: string): string[] {
  const matches =
    input.match(
      /(?:https?:\/\/|www\.|(?:www\.)?(?:youtube\.com|youtu\.be|music\.youtube\.com|tiktok\.com|vm\.tiktok\.com|vt\.tiktok\.com|instagram\.com|instagr\.am)\/)[^\s<>"',]+/gi,
    ) ?? [];
  const seen = new Set<string>();
  const urls: string[] = [];
  for (let token of matches) {
    token = token.trim().replace(/[)\].;!?]+$/g, "");
    if (!token) continue;
    if (/^www\./i.test(token)) token = `https://${token}`;
    else if (!/^https?:\/\//i.test(token)) token = `https://${token}`;
    if (!seen.has(token)) {
      seen.add(token);
      urls.push(token);
    }
  }
  return urls;
}

export function looksLikeUrl(text: string): boolean {
  return extractUrls(text).length > 0;
}

export function firstClipboardLink(text: string): string | null {
  return extractUrls(text)[0] ?? null;
}
