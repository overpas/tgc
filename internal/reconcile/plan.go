package reconcile

import (
	"context"
	"strconv"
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
	mode      string
}

func (p *pendingPlan) approvedNote() string {
	if p.mode == "" {
		return approvedPrefix
	}

	return approvedPrefix + " Mode: " + p.mode + "."
}

func (l *loop) askPlan(live *liveSession, event owned.Event) {
	l.nextRequest++
	key := strconv.Itoa(l.nextRequest)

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

	asked := &pendingPlan{
		live: live, requestID: event.Request.ID, key: key, receipt: receipt, mode: event.ModeLabel,
	}
	l.plans[key] = asked
	live.plan = asked
}

func (l *loop) settlePlan(asked *pendingPlan, outcome string) {
	delete(l.plans, asked.key)

	if asked.live.plan == asked {
		asked.live.plan = nil
	}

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
	err := asked.live.session.ApprovePlan(asked.requestID)
	if err != nil {
		l.settlePlan(asked, sessionEndedOutcome)

		return false
	}

	l.settlePlan(asked, asked.approvedNote())

	return true
}

func (l *loop) revisePlan(asked *pendingPlan, message, outcome string) bool {
	err := asked.live.session.RevisePlan(asked.requestID, message)
	if err != nil {
		l.settlePlan(asked, sessionEndedOutcome)

		return false
	}

	l.settlePlan(asked, outcome)

	return true
}
