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
		live: live, requestID: event.Request.ID, key: key, receipt: receipt, mode: event.Mode,
	}
	l.plans[key] = asked
	live.plan = asked
}

func (l *loop) settlePlan(asked *pendingPlan, outcome string) {
	delete(l.plans, asked.key)

	if asked.live.plan == asked {
		asked.live.plan = nil
	}

	err := l.sends.Revise(asked.receipt, bot.Revision{
		Text: asked.receipt.Noted(outcome), Rows: nil, Formatted: true, Urgent: true,
	})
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

	if choice == approveData {
		err := asked.live.session.ApprovePlan(asked.requestID)
		if err != nil {
			l.answer(ctx, callback.ID, planClosed)
			l.settlePlan(asked, sessionEndedOutcome)

			return
		}

		l.answer(ctx, callback.ID, "")
		l.settlePlan(asked, asked.approvedNote())

		return
	}

	l.revisePlan(ctx, asked, keepMessage, keptOutcome, callback.ID)
}

func (l *loop) revisePlan(
	ctx context.Context, asked *pendingPlan, message, outcome, callbackID string,
) {
	err := asked.live.session.RevisePlan(asked.requestID, message)
	if err != nil {
		if callbackID != "" {
			l.answer(ctx, callbackID, planClosed)
		}

		l.settlePlan(asked, sessionEndedOutcome)

		return
	}

	if callbackID != "" {
		l.answer(ctx, callbackID, "")
	}

	l.settlePlan(asked, outcome)
}
