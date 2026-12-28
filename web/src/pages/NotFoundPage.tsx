import { AppShell, PageHeader } from '@wargasipil/san-ui-kit';
import { MapPinOffIcon } from 'lucide-react';
import { AppLink } from '../components/AppLink';
import { NothingYet } from '../components/NothingYet';

// NotFoundPage is any path the app does not know.
export function NotFoundPage({ path }: { path: string }) {
  return (
    <AppShell.Page>
      <PageHeader.Root>
        <PageHeader.Title>Not found</PageHeader.Title>
      </PageHeader.Root>
      <NothingYet icon={<MapPinOffIcon />} title={`No page at ${path}`}>
        Open the <AppLink href="/recorder">Recorder</AppLink> or pick a page in the menu.
      </NothingYet>
    </AppShell.Page>
  );
}
