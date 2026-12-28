package server

import (
	"context"
	"errors"
	"path/filepath"
	"sort"

	"connectrpc.com/connect"

	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
)

type simService struct{ s *Server }

func (s *Server) simStore() *sim.Store { return sim.NewStore(filepath.Join(s.cfg.Data, "sim")) }

// loadAccount maps the store's errors to Connect codes.
func (s *Server) loadAccount(id string) (sim.State, error) {
	st, err := s.simStore().Load(id)
	switch {
	case errors.Is(err, sim.ErrBadAccountID):
		return st, connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, sim.ErrNoAccount):
		return st, connect.NewError(connect.CodeNotFound, err)
	case err != nil:
		return st, internal(err)
	}
	return st, nil
}

func (r simService) ListAccounts(context.Context, *connect.Request[pb.ListAccountsRequest]) (*connect.Response[pb.ListAccountsResponse], error) {
	all, err := r.s.simStore().List()
	if err != nil {
		return nil, internal(err)
	}
	out := &pb.ListAccountsResponse{}
	for _, a := range all {
		out.Accounts = append(out.Accounts, accountPB(a))
	}
	return connect.NewResponse(out), nil
}

func (r simService) GetAccount(_ context.Context, req *connect.Request[pb.GetAccountRequest]) (*connect.Response[pb.GetAccountResponse], error) {
	st, err := r.s.loadAccount(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	out := &pb.GetAccountResponse{Account: accountPB(st)}
	if t := st.Tick; t != nil {
		for _, p := range t.Positions {
			pp := positionPB(p.Position)
			pp.Closing = p.Closing
			out.Positions = append(out.Positions, pp)
		}
		for _, o := range t.Orders {
			out.Orders = append(out.Orders, orderPB(o))
		}
		names := make([]string, 0, len(t.Quotes))
		for k := range t.Quotes {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			q := t.Quotes[k]
			out.Quotes = append(out.Quotes, &pb.Quote{Instrument: q.Instrument, Time: ts(q.Time), Bid: q.Bid, Ask: q.Ask})
		}
	}
	runs, err := sim.Read[sim.Run](r.s.simStore(), st.ID, sim.FileRuns)
	if err != nil {
		return nil, internal(err)
	}
	for _, x := range runs {
		out.Runs = append(out.Runs, &pb.SimRun{Playbook: x.Playbook, Instrument: x.Instrument, Timeframes: x.Timeframes,
			From: ts(x.From), To: ts(x.To), Data: x.Data, Risk: x.Risk, StartBalance: x.StartBalance, EndBalance: x.EndBalance,
			Trades: int32(x.Trades), Missed: int32(x.Missed), NetProfit: x.NetProfit, Notes: x.Notes, RanAt: ts(x.RanAt)})
	}
	return connect.NewResponse(out), nil
}

func (r simService) ListTrades(_ context.Context, req *connect.Request[pb.ListTradesRequest]) (*connect.Response[pb.ListTradesResponse], error) {
	st, err := r.s.loadAccount(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	trades, err := sim.Read[broker.Trade](r.s.simStore(), st.ID, sim.FileTrades)
	if err != nil {
		return nil, internal(err)
	}
	trades = reversed(trades)
	start, end, next, err := page(len(trades), req.Msg.PageSize, req.Msg.PageToken)
	if err != nil {
		return nil, err
	}
	out := &pb.ListTradesResponse{NextPageToken: next, Total: int32(len(trades))}
	for _, t := range trades[start:end] {
		out.Trades = append(out.Trades, &pb.Trade{PositionId: t.PositionID, OrderId: t.OrderID, Instrument: t.Instrument,
			Side: string(t.Side), Lots: t.Lots, Entry: t.Entry, Exit: t.Exit, Sl: t.SL, FinalSl: t.FinalSL, Tp: t.TP,
			OpenTime: ts(t.OpenTime), CloseTime: ts(t.CloseTime), Gross: t.Gross, Commission: t.Commission, Swap: t.Swap,
			Net: t.Net, Risk: t.Risk, R: t.R, Reason: t.Reason, Tag: t.Tag, Strategy: t.Strategy})
	}
	return connect.NewResponse(out), nil
}

func (r simService) EquityCurve(_ context.Context, req *connect.Request[pb.EquityCurveRequest]) (*connect.Response[pb.EquityCurveResponse], error) {
	st, err := r.s.loadAccount(req.Msg.Id)
	if err != nil {
		return nil, err
	}
	pts, err := sim.Read[sim.EquityPoint](r.s.simStore(), st.ID, sim.FileEquity)
	if err != nil {
		return nil, internal(err)
	}
	out := &pb.EquityCurveResponse{Total: int32(len(pts))}
	for _, p := range thin(pts, clamp(req.Msg.MaxPoints, 500, 5000)) {
		out.Points = append(out.Points, &pb.EquityPoint{Time: ts(p.Time), Balance: p.Balance, Equity: p.Equity})
	}
	return connect.NewResponse(out), nil
}

// thin keeps at most max items, evenly spaced, always the first and the
// last.
func thin[T any](xs []T, max int) []T {
	if len(xs) <= max || max < 2 {
		return xs
	}
	out := make([]T, 0, max)
	for i := range max {
		out = append(out, xs[i*(len(xs)-1)/(max-1)])
	}
	return out
}

func accountPB(a sim.State) *pb.SimAccount {
	return &pb.SimAccount{Id: a.ID, Mode: a.Mode, Currency: a.Currency, Leverage: int32(a.Leverage), StartBalance: a.StartBalance,
		Balance: a.Balance, Equity: a.Equity, Margin: a.Margin, Open: int32(a.Open), Trades: int32(a.Trades), NetProfit: a.NetProfit,
		Created: ts(a.Created), Updated: ts(a.Updated), Last: ts(a.Last), StoppedOut: a.StoppedOut, Note: a.Note}
}

func positionPB(p broker.Position) *pb.Position {
	return &pb.Position{Id: p.ID, OrderId: p.OrderID, Instrument: p.Instrument, Side: string(p.Side), Lots: p.Lots, Entry: p.Entry,
		Sl: p.SL, Tp: p.TP, OpenTime: ts(p.OpenTime), Commission: p.Commission, Swap: p.Swap, Profit: p.Profit, Margin: p.Margin,
		Tag: p.Tag}
}

func orderPB(o broker.Order) *pb.Order {
	return &pb.Order{Id: o.ID, Kind: o.Kind, Type: o.Type, Price: o.Price, Instrument: o.Instrument, Side: string(o.Side),
		Lots: o.Lots, Sl: o.SL, Tp: o.TP, Position: o.Position, Reason: o.Reason, Tag: o.Tag, Placed: ts(o.Placed),
		FillAfter: ts(o.FillAfter)}
}
