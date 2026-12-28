import { SanProvider } from '@wargasipil/san-ui-kit';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <SanProvider defaultLang="en">
      <App />
    </SanProvider>
  </StrictMode>,
);
