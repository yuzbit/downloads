import type { ReactNode } from 'react'

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** The words of a search query to highlight: split on spaces, wildcard characters dropped */
export const hitWords = (q: string) =>
  q
    .toLowerCase()
    .replace(/[*?]/g, ' ')
    .split(/\s+/)
    .filter(Boolean)

/** Marks the parts of a text that match a search, ignoring case. The same as YesNAS uses for every search, so matches look alike */
export function Highlight({ text, q }: { text: string; q: string | string[] }): ReactNode {
  const words = typeof q === 'string' ? hitWords(q) : q.filter(Boolean)
  if (!text || !words.length) return text
  // longer words first, so 'abc' wins over 'a' where both match
  const re = new RegExp(`(${[...words].sort((a, b) => b.length - a.length).map(esc).join('|')})`, 'gi')
  return text.split(re).map((s, i) =>
    i % 2 ? (
      <mark key={i} className='hit'>
        {s}
      </mark>
    ) : (
      s
    ),
  )
}
