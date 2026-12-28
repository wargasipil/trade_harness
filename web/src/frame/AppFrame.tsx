import { AppShell, type MenuTree, ThemeSwitch } from '@wargasipil/san-ui-kit';
import { ActivityIcon, BotIcon, ShieldAlertIcon, WalletIcon } from 'lucide-react';
import type { ReactNode } from 'react';
import { type MenuValue, hrefOf } from '../lib/route';
import { navigate } from '../lib/useRoute';
import { useLiveStatus } from '../status/context';
import { AppIcon } from './parts/AppIcon';
import { KillBadge } from './parts/KillBadge';
import { OfflineBar } from './parts/OfflineBar';

export interface AppFrameProps {
  // page is the sidebar item that is current.
  page: MenuValue | undefined;
  children: ReactNode;
}

// AppFrame is the kit's AppShell around every page: the sidebar (one menu
// tree, also the phone's menu drawer), the thin top bar with the app icon
// and the theme switch, and the phone's bottom bar. The Risk item carries a
// red KILL badge while the kill switch is tripped, so it shows on every page.
export function AppFrame({ page, children }: AppFrameProps) {
  const { snapshot } = useLiveStatus();
  const tripped = snapshot?.kill?.tripped ?? false;
  const menu: MenuTree = [
    {
      label: 'Market',
      items: [{ value: 'recorder', label: 'Recorder', icon: <ActivityIcon />, href: hrefOf({ page: 'recorder' }) }],
    },
    {
      label: 'Trading',
      items: [
        { value: 'sim', label: 'Sim accounts', shortLabel: 'Accounts', icon: <WalletIcon />, href: hrefOf({ page: 'sim' }) },
        {
          value: 'risk',
          label: 'Risk',
          icon: <ShieldAlertIcon />,
          href: hrefOf({ page: 'risk' }),
          badge: tripped ? <KillBadge /> : undefined,
        },
      ],
    },
    {
      label: 'Agent',
      items: [{ value: 'agent', label: 'Agent', icon: <BotIcon />, href: hrefOf({ page: 'agent' }) }],
    },
  ];

  return (
    <AppShell.Root
      menu={menu}
      value={page ?? ''}
      onValueChange={({ value, event }) => {
        event.preventDefault();
        navigate(hrefOf({ page: value as MenuValue }));
      }}
    >
      <AppShell.TopBar brand={<AppShell.Brand icon={<AppIcon />}>trade_harness</AppShell.Brand>} actions={<ThemeSwitch />} />
      <AppShell.Sidebar />
      <AppShell.Main>
        <OfflineBar />
        {children}
      </AppShell.Main>
      <AppShell.BottomBar />
    </AppShell.Root>
  );
}
