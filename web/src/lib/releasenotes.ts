// Release notes come from GitHub as Markdown. They are rendered from these
// blocks with plain text nodes only – never as HTML – so a tampered feed
// cannot inject markup.

export type Inline = { t: 'text' | 'b' | 'i' | 'code'; v: string } | { t: 'link'; v: string; href: string };
export type Block = { t: 'h' | 'p'; v: Inline[] } | { t: 'ul'; items: Inline[][] } | { t: 'pre'; v: string };

/** Picks the section for the language: the notes are English, then "---", then German. */
export function pickLang(body: string, lang: string): string {
  const parts = body.replace(/\r\n/g, '\n').split(/^---[ \t]*$/m);
  const text = parts.length > 1 && lang === 'de' ? parts[1] : parts[0];
  return text.replace(/^\*Deutsch weiter unten\.?\*[ \t]*$/m, '').trim();
}

const inlineRe = /\*\*([^*]+)\*\*|`([^`]+)`|\[([^\]]+)\]\((https:\/\/[^)\s]+)\)|(?<![\w*])\*([^*\s][^*]*?)\*(?![\w*])/g;

export function inline(s: string): Inline[] {
  const out: Inline[] = [];
  let last = 0;
  for (const m of s.matchAll(inlineRe)) {
    if (m.index > last) out.push({ t: 'text', v: s.slice(last, m.index) });
    if (m[1] !== undefined) out.push({ t: 'b', v: m[1] });
    else if (m[2] !== undefined) out.push({ t: 'code', v: m[2] });
    else if (m[3] !== undefined) out.push({ t: 'link', v: m[3], href: m[4] });
    else out.push({ t: 'i', v: m[5] });
    last = m.index + m[0].length;
  }
  if (last < s.length) out.push({ t: 'text', v: s.slice(last) });
  return out;
}

/** Splits Markdown into headings, paragraphs, lists and code blocks. The
 * first heading ("Netward x.y.z – …") is left out: the dialog has its own. */
export function parse(md: string): Block[] {
  const blocks: Block[] = [];
  let para: string[] = [];
  let item: string[] | null = null;
  let items: string[][] = [];
  let code: string[] | null = null;
  const flush = () => {
    if (para.length) blocks.push({ t: 'p', v: inline(para.join(' ')) });
    para = [];
    if (item) items.push(item);
    item = null;
    if (items.length) blocks.push({ t: 'ul', items: items.map((it) => inline(it.join(' '))) });
    items = [];
  };
  for (const raw of md.replace(/\r\n/g, '\n').split('\n')) {
    if (code) {
      if (/^\s*```/.test(raw)) {
        blocks.push({ t: 'pre', v: code.join('\n') });
        code = null;
      } else code.push(raw);
      continue;
    }
    const line = raw.trimEnd();
    if (/^\s*```/.test(line)) {
      flush();
      code = [];
    } else if (line.trim() === '') {
      flush();
    } else if (/^#{1,6}\s/.test(line)) {
      flush();
      blocks.push({ t: 'h', v: inline(line.replace(/^#+\s+/, '')) });
    } else if (/^\s{0,3}[-*]\s+/.test(line)) {
      if (para.length) flush();
      if (item) items.push(item);
      item = [line.replace(/^\s*[-*]\s+/, '')];
    } else if (item && /^\s/.test(line)) {
      item.push(line.trim());
    } else {
      if (item) flush();
      para.push(line.trim());
    }
  }
  if (code) blocks.push({ t: 'pre', v: (code as string[]).join('\n') });
  flush();
  if (blocks[0]?.t === 'h') blocks.shift();
  return blocks;
}
