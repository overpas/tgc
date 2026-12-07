package reconcile

import (
	"context"
	"strings"

	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/session/owned"
)

const (
	planPrefix     = "l:"
	approveData    = "a"
	keepData       = "k"
	planTitle      = "**Plan for approval**\n\n"
	planClosed     = "This plan is no longer open."
	notApproved    = "Not approved."
	keptOutcome    = "Not approved. Write what to change."
	keepMessage    = "The owner wants to change the plan and will write the change."
	approveButton  = "Approve"
	keepButton     = "Keep planning"
	approvedPrefix = "Approved."
)

type pendingPlan struct {
	live      *liveSession
	requestID string
	key       string
	receipt   *bot.Receipt
	modeLabel string
	number    int
}

func (p *pendingPlan) approvedNote() string {
	if p.modeLabel == "" {
		return approvedPrefix
	}

	return approvedPrefix + " Mode: " + p.modeLabel + "."
}

func (l *loop) askPlan(live *liveSession, event owned.Event) {
	key := l.newButtonKey()

	rows := [][]bot.Button{{
		{Text: approveButton, Data: planPrefix + key + ":" + approveData},
		{Text: keepButton, Data: planPrefix + key + ":" + keepData},
	}}

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: live.key.chatID, ThreadID: live.key.threadID, Text: planTitle + event.Text,
		Markdown: true, Urgent: true, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send a plan: %v", err)

		return
	}

	l.plans[key] = &pendingPlan{
		live: live, requestID: event.Request.ID, key: key, receipt: receipt,
		modeLabel: event.ModeLabel, number: l.nextRequest,
	}
}

func (l *loop) oldestPlan(live *liveSession) *pendingPlan {
	var oldest *pendingPlan

	for _, asked := range l.plans {
		if asked.live == live && (oldest == nil || asked.number < oldest.number) {
			oldest = asked
		}
	}

	return oldest
}

func (l *loop) settlePlan(asked *pendingPlan, outcome string) {
	delete(l.plans, asked.key)

	err := l.sends.Note(asked.receipt, outcome)
	if err != nil {
		l.reportf("Cannot edit the plan message: %v", err)
	}
}

func (l *loop) tapPlan(ctx context.Context, callback bot.Callback) {
	key, choice, _ := strings.Cut(strings.TrimPrefix(callback.Data, planPrefix), ":")

	asked, found := l.plans[key]
	if !found {
		l.answer(ctx, callback.ID, planClosed)

		return
	}

	var taken bool

	switch choice {
	case approveData:
		taken = l.approvePlan(asked)
	default:
		taken = l.revisePlan(asked, keepMessage, keptOutcome)
	}

	if !taken {
		l.answer(ctx, callback.ID, planClosed)

		return
	}

	l.answer(ctx, callback.ID, "")
}

func (l *loop) approvePlan(asked *pendingPlan) bool {
	label, err := asked.live.session.ApprovePlan(asked.requestID)
	if err != nil {
		l.settlePlan(asked, outcomeOf(err))

		return false
	}

	if label != "" {
		asked.modeLabel = label
	}

	l.settlePlan(asked, asked.approvedNote())

	return true
}

func (l *loop) revisePlan(asked *pendingPlan, message, outcome string) bool {
	err := asked.live.session.RevisePlan(asked.requestID, message)
	if err != nil {
		l.settlePlan(asked, outcomeOf(err))

		return false
	}

	l.settlePlan(asked, outcome)

	return true
}
