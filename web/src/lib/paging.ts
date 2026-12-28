// collectPages reads a paged list RPC (pageToken / nextPageToken, newest
// first) page after page until the last page or until `cap` items, so a
// table can sort and page the rows in the browser. `truncated` tells the
// page to say that only the newest `cap` are shown.

export interface Page<T> {
  items: T[];
  nextPageToken: string;
  total: number;
}

export interface Collected<T> {
  items: T[];
  total: number;
  truncated: boolean;
}

export async function collectPages<T>(
  fetchPage: (pageToken: string, pageSize: number) => Promise<Page<T>>,
  cap = 2000,
  pageSize = 500,
): Promise<Collected<T>> {
  const items: T[] = [];
  let token = '';
  let total = 0;
  for (;;) {
    const p = await fetchPage(token, Math.min(pageSize, cap - items.length));
    items.push(...p.items);
    total = p.total;
    token = p.nextPageToken;
    if (!token || items.length >= cap || p.items.length === 0) break;
  }
  return { items: items.slice(0, cap), total: Math.max(total, items.length), truncated: total > Math.min(items.length, cap) };
}
