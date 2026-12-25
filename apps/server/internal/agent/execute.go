package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Confirmation 是合在一起问员工一次的几个调用。
type Confirmation struct {
	// 按模型给出的顺序。
	Calls []ConfirmCall
	// 问的时候，最后一个已经开始的调用。界面把确认卡片排在它后面。
	AfterCallID string
}

type ConfirmCall struct{ ID, Title, Body string }

// ConfirmFunc 请员工一起决定几个调用，等到他答复。同意时返回 report，每执行完一个调用用它报告结果；
// 没有同意时 report 为 nil，refusal 是告诉模型的原因。
type ConfirmFunc func(context.Context, Confirmation) (report func(i int, ok bool, shown string), refusal string, err error)

// batch 是一条模型消息里的全部调用。started、results 和 missing 与 calls 一一对应。
type batch struct {
	calls   []Block
	tools   map[string]*Tool
	emit    func(Event)
	confirm ConfirmFunc

	started []time.Time
	results []Message
	missing []*UnauthorizedError
}

// execute 执行一条模型消息里的全部调用，按原来的顺序返回结果，和缺少哪些系统的授权。
//
// 不需要确认的串行调用单独执行，把这一批隔成几段，各段依次进行，保住模型给出的先后（例如先写脚本再运行）。
// 一段之内，其他调用马上并发执行；需要确认的合在一起问一次，同意后再按顺序逐个执行。
func execute(ctx context.Context, calls []Block, tools map[string]*Tool, emit func(Event), confirm ConfirmFunc) ([]Message, []*UnauthorizedError) {
	b := &batch{
		calls: calls, tools: tools, emit: emit, confirm: confirm,
		started: make([]time.Time, len(calls)), results: make([]Message, len(calls)), missing: make([]*UnauthorizedError, len(calls)),
	}
	from := 0
	for i, c := range calls {
		if t := tools[c.Name]; t == nil || !t.Sequential || t.Prepare != nil {
			continue
		}
		b.segment(ctx, from, i)
		b.start(i)
		b.execute(ctx, i)
		from = i + 1
	}
	b.segment(ctx, from, len(calls))

	var missing []*UnauthorizedError
	for _, m := range b.missing {
		if m != nil && !slices.ContainsFunc(missing, func(x *UnauthorizedError) bool { return x.Target == m.Target }) {
			missing = append(missing, m)
		}
	}
	return b.results, missing
}

// segment 执行第 from 到 to-1 个调用，它们之间没有要单独执行的。
func (b *batch) segment(ctx context.Context, from, to int) {
	var others sync.WaitGroup
	defer others.Wait()
	var toConfirm []int
	for i := from; i < to; i++ {
		// 开始事件在这里依次发出，不放进并发的部分，界面上的顺序才和调用顺序一致。
		b.start(i)
		if t := b.tools[b.calls[i].Name]; t != nil && t.Prepare != nil {
			toConfirm = append(toConfirm, i)
		} else {
			others.Go(func() { b.execute(ctx, i) })
		}
	}

	var ready []int
	var proposals []*Proposal
	var ask Confirmation
	for _, i := range toConfirm {
		c := b.calls[i]
		var p *Proposal
		err := guard(ctx, func() (err error) {
			p, err = b.tools[c.Name].Prepare(ctx, json.RawMessage(argsJSON(c.Arguments)))
			return err
		})
		if err != nil {
			b.finish(i, Result{}, err)
			continue
		}
		ready, proposals = append(ready, i), append(proposals, p)
		ask.Calls = append(ask.Calls, ConfirmCall{c.ID, p.Title, p.Body})
	}
	if len(ready) == 0 {
		return
	}
	ask.AfterCallID = b.calls[to-1].ID
	report, refusal, err := b.confirm(ctx, ask)
	if report == nil {
		for _, i := range ready {
			b.finish(i, Result{Text: refusal}, err)
		}
		return
	}
	// 有副作用的调用不和这一段里的其他调用同时进行。
	others.Wait()
	for k, i := range ready {
		var r Result
		// 没有执行到就停止了，卡片上写明。
		shown := "已停止，没有执行"
		err := guard(ctx, func() (err error) {
			shown = ""
			r, shown, err = proposals[k].Run(ctx)
			return err
		})
		report(k, err == nil, shown)
		b.finish(i, r, err)
	}
}

func (b *batch) start(i int) {
	c := b.calls[i]
	b.started[i] = time.Now()
	b.emit(Event{Type: "tool_start", ToolCallID: c.ID, Name: c.Name, Meta: c.Meta})
}

func (b *batch) execute(ctx context.Context, i int) {
	c := b.calls[i]
	t := b.tools[c.Name]
	if t == nil {
		b.finish(i, Result{}, fmt.Errorf("Tool %s not found. Available tools: %s", c.Name, strings.Join(slices.Sorted(maps.Keys(b.tools)), ", ")))
		return
	}
	var r Result
	err := guard(ctx, func() (err error) {
		r, err = t.Execute(ctx, json.RawMessage(argsJSON(c.Arguments)))
		return err
	})
	b.finish(i, r, err)
}

func (b *batch) finish(i int, r Result, err error) {
	c := b.calls[i]
	msg := Message{
		Role: RoleToolResult, ToolCallID: c.ID, ToolName: c.Name, Details: r.Details, Timestamp: now(),
		Call: c, DurationMs: time.Since(b.started[i]).Milliseconds(),
	}
	if err != nil {
		b.missing[i], _ = errors.AsType[*UnauthorizedError](err)
		r, msg.IsError = Result{Text: err.Error()}, true
		if msg.Details == nil {
			msg.Details = map[string]any{}
		}
	}
	msg.Content = Content{{Type: "text", Text: r.Text}}
	for _, im := range r.Images {
		msg.Content = append(msg.Content, Block{Type: "image", Data: im.Data, MimeType: im.MimeType})
	}
	b.results[i] = msg
}

// guard 执行工具的代码：run 已经停止时不执行，panic 当作出错。
func guard(ctx context.Context, fn func() error) (err error) {
	if ctx.Err() != nil {
		return errors.New("aborted")
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("tool crashed: %v", p)
		}
	}()
	return fn()
}
