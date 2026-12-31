type Query = { data?: unknown; isError: boolean }

// "+" marks a count that covers only the records loaded so far. A failed read is not zero.
export function countText(query: Query, value: number, more: boolean): string {
  if (!query.data) return query.isError ? 'Unavailable' : 'Loading'
  return more ? `${value}+` : String(value)
}
