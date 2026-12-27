# trade_harness

> Work in progress: design phase, no code yet.

An AI agent harness for trading, starting with XAUUSD on MT5.

The LLM is the **operator, not the predictor**:

- **Playbooks**: entries and exits come from deterministic, backtested rule code.
- **Regime first**: the LLM reads the market story (what's driving price right
  now) and labels the regime, and a fixed regime → playbook table selects what
  runs, including "no trade".
- **Risk engine**: hard limits in plain code (max lot, max daily loss, SL
  required, news blackout, kill switch). The AI can only propose, and the code
  accepts or refuses.
- **SimBroker**: a simulator fed by live ticks and news, behind the same
  `Broker` interface as MT5 demo and live. Several agents can run side by side
  (a learning agent, a no-memory control, a rule baseline).
- **Learning loop**: a journal, then a review, then proposed lessons, then human
  approval. Lessons are notes reloaded into context, not model training, and each
  one is validated on other periods and regimes before it becomes a rule.
