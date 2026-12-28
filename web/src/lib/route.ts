// Routes of the app. The pages live under real paths (/recorder,
// /sim/<account>, ...); the server answers every path without a file with
// index.html, so a reload or a pasted link opens the same page.

export type Route =
  | { page: 'recorder' }
  | { page: 'sim' }
  | { page: 'account'; id: string }
  | { page: 'risk' }
  | { page: 'agent' }
  | { page: 'session'; id: string }
  | { page: 'notFound'; path: string };

// MenuValue is the sidebar item a route belongs to.
export type MenuValue = 'recorder' | 'sim' | 'risk' | 'agent';

// parseRoute reads a location pathname. "/" opens the Recorder.
export function parseRoute(pathname: string): Route {
  const parts = pathname
    .split('/')
    .filter((p) => p !== '')
    .map(safeDecode);
  if (parts.length === 0) return { page: 'recorder' };
  const [head, id, ...rest] = parts;
  if (rest.length === 0) {
    if (head === 'recorder' && id === undefined) return { page: 'recorder' };
    if (head === 'risk' && id === undefined) return { page: 'risk' };
    if (head === 'sim') return id === undefined ? { page: 'sim' } : { page: 'account', id };
    if (head === 'agent') return id === undefined ? { page: 'agent' } : { page: 'session', id };
  }
  return { page: 'notFound', path: pathname };
}

// hrefOf is the path of a route.
export function hrefOf(route: Route): string {
  switch (route.page) {
    case 'recorder':
      return '/recorder';
    case 'sim':
      return '/sim';
    case 'account':
      return `/sim/${encodeURIComponent(route.id)}`;
    case 'risk':
      return '/risk';
    case 'agent':
      return '/agent';
    case 'session':
      return `/agent/${encodeURIComponent(route.id)}`;
    case 'notFound':
      return route.path;
  }
}

// menuValueOf is the sidebar item that is current on a route.
export function menuValueOf(route: Route): MenuValue | undefined {
  switch (route.page) {
    case 'recorder':
      return 'recorder';
    case 'sim':
    case 'account':
      return 'sim';
    case 'risk':
      return 'risk';
    case 'agent':
    case 'session':
      return 'agent';
    case 'notFound':
      return undefined;
  }
}

function safeDecode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}
