package reconcile

import (
	"context"
	"slices"
	"strings"
	"time"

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
	owner     requestOwner
	topic     topicKey
	target    answerTarget
	requestID string
	key       string
	receipt   *bot.Receipt
	number    int
	modeTimer *time.Timer
}

func approvalNote(prefix, modeLabel string) string {
	if modeLabel == "" {
		return prefix
	}

	return prefix + " Mode: " + modeLabel + "."
}

func (l *loop) askPlan(live *liveSession, event owned.Event) {
	target := liveTarget{requestAnswers: live.session}

	l.sendPlan(live, live.key, target, event.Request.ID, event.Text)
}

func (l *loop) sendPlan(
	owner requestOwner, topic topicKey, target answerTarget, requestID, text string,
) *pendingPlan {
	key, number := l.newButtonKey()

	rows := [][]bot.Button{{
		{Text: approveButton, Data: planPrefix + key + ":" + approveData},
		{Text: keepButton, Data: planPrefix + key + ":" + keepData},
	}}

	receipt, err := l.sends.Send(bot.Outgoing{
		ChatID: topic.chatID, ThreadID: topic.threadID, Text: planTitle + text,
		Format: bot.FormatMarkdown, Urgent: true, Silent: false, ReplyTo: 0, Rows: rows,
	})
	if err != nil {
		l.reportf("Cannot send a plan: %v", err)

		return nil
	}

	asked := &pendingPlan{
		owner: owner, topic: topic, target: target, requestID: requestID, key: key,
		receipt: receipt, number: number, modeTimer: nil,
	}
	l.plans[key] = asked

	return asked
}

func oldestPlan(plans map[string]*pendingPlan, owner requestOwner) *pendingPlan {
	var oldest *pendingPlan

	for _, asked := range plans {
		if asked.owner == owner && (oldest == nil || asked.number < oldest.number) {
			oldest = asked
		}
	}

	return oldest
}

func plansOf(plans map[string]*pendingPlan, owner requestOwner) []*pendingPlan {
	var found []*pendingPlan

	for _, asked := range plans {
		if asked.owner == owner {
			found = append(found, asked)
		}
	}

	slices.SortFunc(found, func(first, second *pendingPlan) int {
		return first.number - second.number
	})

	return found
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
	if !found || asked.topic.chatID != callback.ChatID {
		l.answer(ctx, callback.ID, planClosed)

		return
	}

	var taken bool

	switch choice {
	case approveData:
		taken = l.approvePlan(asked)
	default:
		taken = l.revisePlan(asked, keepMessage, keptOutcome, true)
	}

	if !taken {
		l.answer(ctx, callback.ID, planClosed)

		return
	}

	l.answer(ctx, callback.ID, "")
}

func (l *loop) approvePlan(asked *pendingPlan) bool {
	label, modeLater, err := asked.target.ApprovePlan(asked.requestID)

	switch {
	case err != nil:
		l.settlePlan(asked, asked.target.PlanFailure(err))
		asked.target.AfterAnswer(false)

		return false
	case modeLater:
		delete(l.plans, asked.key)
		asked.target.AwaitMode(asked)
		asked.target.AfterAnswer(false)

		return true
	}

	l.settlePlan(asked, approvalNote(approvedPrefix, label))
	asked.target.AfterAnswer(false)

	return true
}

func (l *loop) revisePlan(asked *pendingPlan, message, outcome string, stop bool) bool {
	err := asked.target.RevisePlan(asked.requestID, message, stop)
	if err != nil {
		l.settlePlan(asked, asked.target.PlanFailure(err))
		asked.target.AfterAnswer(false)

		return false
	}

	l.settlePlan(asked, outcome)
	asked.target.AfterAnswer(stop)

	return true
}
