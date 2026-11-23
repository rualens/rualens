/** A piece of highlighted code: its kind sets the color, plain text has none. */
export interface Token {
  kind?: 'tag' | 'attr' | 'value' | 'punct' | 'comment' | 'key' | 'number'
  text: string
}

const xmlPattern = /(<!--[\s\S]*?-->|<\?[\s\S]*?\?>|<!\[CDATA\[[\s\S]*?\]\]>)|(<\/?)([\w:.-]+)((?:\s+[\w:.-]+\s*=\s*(?:"[^"]*"|'[^']*'))*)\s*(\/?>)/g
const attrPattern = /(\s+)([\w:.-]+)(\s*=\s*)("[^"]*"|'[^']*')/g

/** highlightXML splits XML into tag names, attributes, punctuation and comments; text stays plain. */
export function highlightXML(src: string): Token[] {
  const out: Token[] = []
  let last = 0
  for (const m of src.matchAll(xmlPattern)) {
    if (m.index > last) out.push({ text: src.slice(last, m.index) })
    if (m[1]) {
      out.push({ kind: 'comment', text: m[1] })
    } else {
      out.push({ kind: 'punct', text: m[2] }, { kind: 'tag', text: m[3] })
      for (const a of m[4].matchAll(attrPattern)) {
        out.push({ text: a[1] }, { kind: 'attr', text: a[2] }, { kind: 'punct', text: a[3] }, { kind: 'value', text: a[4] })
      }
      out.push({ kind: 'punct', text: m[0].slice(m[2].length + m[3].length + m[4].length) })
    }
    last = m.index + m[0].length
  }
  if (last < src.length) out.push({ text: src.slice(last) })
  return out
}

const jsonPattern = /("(?:[^"\\]|\\.)*")(\s*:)?|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|true|false|null)|([{}[\],])/g

/** highlightJSON splits JSON into keys, strings, numbers and punctuation. */
export function highlightJSON(src: string): Token[] {
  const out: Token[] = []
  let last = 0
  for (const m of src.matchAll(jsonPattern)) {
    if (m.index > last) out.push({ text: src.slice(last, m.index) })
    if (m[1] && m[2]) out.push({ kind: 'key', text: m[1] }, { kind: 'punct', text: m[2] })
    else if (m[1]) out.push({ kind: 'value', text: m[1] })
    else if (m[3]) out.push({ kind: 'number', text: m[3] })
    else out.push({ kind: 'punct', text: m[4] })
    last = m.index + m[0].length
  }
  if (last < src.length) out.push({ text: src.slice(last) })
  return out
}
