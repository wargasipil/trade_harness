import { AppFrame } from './frame/AppFrame';
import { menuValueOf } from './lib/route';
import { useRoute } from './lib/useRoute';
import { NotFoundPage } from './pages/NotFoundPage';
import { AgentPage } from './pages/agent/AgentPage';
import { SessionPage } from './pages/agent/SessionPage';
import { RecorderPage } from './pages/recorder/RecorderPage';
import { RiskPage } from './pages/risk/RiskPage';
import { AccountPage } from './pages/sim/AccountPage';
import { AccountsPage } from './pages/sim/AccountsPage';
import { LiveStatusContext } from './status/context';
import { useWatchStatus } from './status/useWatchStatus';

// App holds the one status stream and picks the page for the route.
export function App() {
  const live = useWatchStatus();
  const route = useRoute();
  return (
    <LiveStatusContext.Provider value={live}>
      <AppFrame page={menuValueOf(route)}>
        {route.page === 'recorder' && <RecorderPage />}
        {route.page === 'sim' && <AccountsPage />}
        {route.page === 'account' && <AccountPage key={route.id} id={route.id} />}
        {route.page === 'risk' && <RiskPage />}
        {route.page === 'agent' && <AgentPage />}
        {route.page === 'session' && <SessionPage key={route.id} id={route.id} />}
        {route.page === 'notFound' && <NotFoundPage path={route.path} />}
      </AppFrame>
    </LiveStatusContext.Provider>
  );
}
