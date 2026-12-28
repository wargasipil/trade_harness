// The Connect clients of the five services (docs/api.md). The app is served
// by `trade_harness serve` on the same origin, and in dev the Vite proxy
// passes /trade_harness.v1.* on, so the base URL is the page's own origin.
import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-web';
import { AgentService } from '../gen/trade_harness/v1/agent_pb';
import { HarnessService } from '../gen/trade_harness/v1/harness_pb';
import { RecorderService } from '../gen/trade_harness/v1/recorder_pb';
import { RiskService } from '../gen/trade_harness/v1/risk_pb';
import { SimService } from '../gen/trade_harness/v1/sim_pb';

const transport = createConnectTransport({ baseUrl: window.location.origin });

export const harness = createClient(HarnessService, transport);
export const recorder = createClient(RecorderService, transport);
export const sim = createClient(SimService, transport);
export const risk = createClient(RiskService, transport);
export const agent = createClient(AgentService, transport);
