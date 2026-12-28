import { risk } from '../../api/client';
import { type Decision, DecisionFilter } from '../../gen/trade_harness/v1/risk_pb';
import { type Collected, collectPages } from '../../lib/paging';
import type { DecisionFilterValue } from '../../lib/risk';
import { useLoad } from '../../lib/useLoad';

const CAP = 2000;

const toFilter: Record<DecisionFilterValue, DecisionFilter> = {
  all: DecisionFilter.UNSPECIFIED,
  allowed: DecisionFilter.ALLOWED,
  refused: DecisionFilter.REFUSED,
};

export interface DecisionsData {
  list: Collected<Decision>;
  counts: Record<DecisionFilterValue, number>;
}

// useDecisions reads the newest decisions for a filter (up to 2,000, the
// table pages them) plus the count of each filter for the chips, and polls
// every 10 s.
export function useDecisions(filter: DecisionFilterValue) {
  return useLoad<DecisionsData>(
    async (signal) => {
      const count = async (f: DecisionFilterValue) =>
        (await risk.listDecisions({ filter: toFilter[f], pageSize: 1 }, { signal })).total;
      const [list, all, allowed, refused] = await Promise.all([
        collectPages(async (pageToken, pageSize) => {
          const r = await risk.listDecisions({ filter: toFilter[filter], pageToken, pageSize }, { signal });
          return { items: r.decisions, nextPageToken: r.nextPageToken, total: r.total };
        }, CAP),
        count('all'),
        count('allowed'),
        count('refused'),
      ]);
      return { list, counts: { all, allowed, refused } };
    },
    [filter],
    10_000,
    'Could not load the decisions',
  );
}
