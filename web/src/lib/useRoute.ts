import { useEffect, useState } from 'react';
import { parseRoute, type Route } from './route.ts';

// navigate goes to a path inside the app without a reload.
export function navigate(href: string) {
  if (href === window.location.pathname) return;
  window.history.pushState(null, '', href);
  window.dispatchEvent(new PopStateEvent('popstate'));
  window.scrollTo(0, 0);
}

// useRoute is the current route; it follows navigate() and the browser's
// back and forward buttons.
export function useRoute(): Route {
  const [route, setRoute] = useState(() => parseRoute(window.location.pathname));
  useEffect(() => {
    const on = () => setRoute(parseRoute(window.location.pathname));
    window.addEventListener('popstate', on);
    return () => window.removeEventListener('popstate', on);
  }, []);
  return route;
}

// linkProps makes an anchor navigate inside the app on a plain click, and
// still open a new tab on Ctrl/middle click.
export function linkProps(href: string) {
  return {
    href,
    onClick(e: { preventDefault(): void; button: number; ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }) {
      if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey) return;
      e.preventDefault();
      navigate(href);
    },
  };
}
