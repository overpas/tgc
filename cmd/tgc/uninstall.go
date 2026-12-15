package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/received"
	"github.com/overpas/tgc/internal/session/attached"
	"github.com/overpas/tgc/internal/store"
)

const errTerminalUninstall notice = "tgc runs in a terminal. Stop it with Ctrl+C first, " +
	"then run tgc uninstall again."

const (
	errDeletionRefused notice = "tgc stays signed in and keeps its files. " +
		"Run tgc uninstall again, or press Return at the delete question to keep the Telegram parts."
	uninstallAgainText = "Run tgc uninstall again."
)

const (
	removalList = "tgc removes this from the Mac:\n" +
		"- the start at login\n" +
		"- the hooks of tgc in the Claude Code settings\n" +
		"- the add-on of tgc in Claude Code, with its copy in the plugin folder\n" +
		"- the sign-in of tgc in Telegram\n" +
		"- the sign-in and the bot token in the keychain\n" +
		"- the files that Telegram sent to the sessions, in the project folders\n" +
		"- the folder of tgc with the state, the settings and the log\n"
	deleteQuestion = "Also delete them in Telegram with all their messages? " +
		"Type delete to delete them, or press Return to keep them. "
)

type telegramItem struct {
	name   string
	delete func(ctx context.Context, account provision.Account) error
}

type leftover struct {
	state    bool
	signedIn bool
	token    bool
	agent    bool
	hooks    bool
	addOn    bool
}

func (l leftover) none() bool {
	return !l.state && !l.signedIn && !l.token && !l.agent && !l.hooks && !l.addOn
}

func uninstall(ctx context.Context, term terminal) error {
	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	err = refuseTerminal(ctx, dir, errTerminalUninstall)
	if err != nil {
		return err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	state, stateFound, err := dir.LoadState()
	if err != nil {
		return fmt.Errorf("read the state: %w", err)
	}

	found, err := inventory(ctx, term, home, stateFound)
	if err != nil {
		return err
	}

	if found.none() {
		return say(term, "There is nothing to uninstall.")
	}

	items := telegramItems(state)

	deleteThem, confirmed := confirm(term, items, found.signedIn)
	if !confirmed {
		return say(term, "Nothing was removed.")
	}

	lock, wasLoaded, err := stopAndLock(ctx, term, dir, home, errTerminalUninstall)
	if err != nil {
		return err
	}

	keepStopped, err := uninstallAll(ctx, term, dir, home, items, found.signedIn, deleteThem)

	_ = lock.Release()

	if err == nil {
		return say(term, stays(items, deleteThem && found.signedIn))
	}

	retry := uninstallAgainText
	if errors.Is(err, errDeletionRefused) {
		retry = ""
	}

	return settleBackground(ctx, term, home, wasLoaded, keepStopped, err, retry)
}

func uninstallAll(
	ctx context.Context,
	term terminal,
	dir store.Dir,
	home string,
	items []telegramItem,
	signedIn, deleteThem bool,
) (bool, error) {
	if signedIn {
		keepStopped, endErr := endInTelegram(ctx, term, items, deleteThem)
		if endErr != nil {
			return keepStopped, endErr
		}
	}

	return true, removeFromMac(ctx, term, home, dir)
}

func confirm(term terminal, items []telegramItem, signedIn bool) (bool, bool) {
	_, _ = fmt.Fprint(term.stdout, removalList+"Type yes to continue: ")

	if term.readLine() != "yes" {
		return false, false
	}

	if len(items) == 0 || !signedIn {
		return false, true
	}

	return askDelete(term, items), true
}

func inventory(ctx context.Context, term terminal, home string, stateFound bool) (leftover, error) {
	signedIn, token, err := storedSecrets()
	if err != nil {
		return leftover{}, err
	}

	_, agent, err := background.Read(home)
	if err != nil {
		return leftover{}, fmt.Errorf("read the start at login: %w", err)
	}

	hooks, err := attached.HasOwn(home)
	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "Cannot read the Claude Code settings: %v\n", err)
	}

	run := attached.FindClaude()

	addOn, addOnErr := attached.HasAddOn(ctx, run, home)
	if addOnErr != nil {
		_, _ = fmt.Fprintf(term.stderr, "Cannot read the plugins of Claude Code: %v\n", addOnErr)
	}

	return leftover{
		state: stateFound, signedIn: signedIn, token: token, agent: agent, hooks: hooks, addOn: addOn,
	}, nil
}

func telegramItems(state store.State) []telegramItem {
	var items []telegramItem

	community := provision.Community{
		ChannelID: state.CommunityChannelID, AccessHash: state.CommunityAccessHash,
	}

	if state.BotUserName != "" {
		userName := state.BotUserName

		items = append(items, telegramItem{
			name: "the bot @" + userName,
			delete: func(ctx context.Context, account provision.Account) error {
				return account.DeleteBot(ctx, userName, community)
			},
		})
	}

	folders := make([]string, 0, len(state.Projects))
	for folder := range state.Projects {
		folders = append(folders, folder)
	}

	slices.Sort(folders)

	for _, folder := range folders {
		group := provision.GroupOf(state.Projects[folder].Group)

		items = append(items, telegramItem{
			name: "the group of the project " + folder,
			delete: func(ctx context.Context, account provision.Account) error {
				return account.DeleteGroup(ctx, group, community)
			},
		})
	}

	if state.Group.ChannelID != 0 {
		group := provision.GroupOf(state.Group)

		items = append(items, telegramItem{
			name: `the group "` + groupTitle + `"`,
			delete: func(ctx context.Context, account provision.Account) error {
				return account.DeleteGroup(ctx, group, community)
			},
		})
	}

	if community.ChannelID != 0 {
		items = append(items, telegramItem{
			name: `the Community "` + communityTitle + `"`,
			delete: func(ctx context.Context, account provision.Account) error {
				return account.DeleteCommunity(ctx, community)
			},
		})
	}

	return items
}

func askDelete(term terminal, items []telegramItem) bool {
	_, _ = fmt.Fprintln(term.stdout, "\ntgc made these in Telegram:")

	for _, item := range items {
		_, _ = fmt.Fprintln(term.stdout, "- "+item.name)
	}

	_, _ = fmt.Fprint(term.stdout, deleteQuestion)

	return term.readLine() == "delete"
}

func endInTelegram(
	ctx context.Context, term terminal, items []telegramItem, deleteThem bool,
) (bool, error) {
	options, err := accountOptions(term)
	if err != nil {
		return false, err
	}

	options.NoUpdates = true

	var done []string

	var failure error

	signedOut := false

	err = provision.Run(ctx, options, func(ctx context.Context, account provision.Account) error {
		if deleteThem {
			done, failure = deleteItems(ctx, account, items)
		}

		if failure == nil {
			var signOutErr error

			signedOut, signOutErr = signOutAccount(ctx, account)

			return signOutErr
		}

		return nil
	})

	telegramChanged := len(done) > 0 || signedOut

	if failure == nil && deleteThem && errors.Is(err, provision.ErrNoAnswer) {
		failure, err = err, nil
	}

	if err != nil {
		return telegramChanged, fmt.Errorf("uninstall failed: %w", err)
	}

	if failure != nil {
		_, _ = fmt.Fprintf(
			term.stdout, "Deleted in Telegram: %s.\nStopped at: %s.\n", listOf(done), failure,
		)

		return telegramChanged, errDeletionRefused
	}

	return telegramChanged, nil
}

func deleteItems(
	ctx context.Context, account provision.Account, items []telegramItem,
) ([]string, error) {
	var done []string

	for _, item := range items {
		err := item.delete(ctx, account)
		if err != nil {
			return done, fmt.Errorf("%s: %w", item.name, err)
		}

		done = append(done, item.name)
	}

	return done, nil
}

func listOf(names []string) string {
	if len(names) == 0 {
		return "nothing"
	}

	return strings.Join(names, ", ")
}

func removeFromMac(ctx context.Context, term terminal, home string, dir store.Dir) error {
	err := attached.Remove(home)
	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "Cannot remove the hooks of tgc: %v\n", err)
	}

	run := attached.FindClaude()

	err = attached.RemoveAddOn(ctx, run, home)
	if err != nil {
		_, _ = fmt.Fprintf(term.stderr, "Cannot remove the add-on of tgc: %v\n", err)
	}

	err = deleteSecrets()
	if err != nil {
		return err
	}

	err = removeStartAtLogin(ctx, home)
	if err != nil {
		return err
	}

	err = errors.Join(background.RemoveLog(home), removeReceivedFiles(dir), dir.Remove())
	if err != nil {
		return fmt.Errorf("delete the files of tgc: %w", err)
	}

	return nil
}

func removeReceivedFiles(dir store.Dir) error {
	state, found, err := dir.LoadState()
	if err != nil {
		return fmt.Errorf("read the state to find the received files: %w", err)
	}

	var failure error

	if found {
		for _, session := range state.Sessions {
			failure = errors.Join(failure, received.RemoveAll(session))
		}
	}

	return failure
}

func stays(items []telegramItem, deleted bool) string {
	message := "tgc is uninstalled. What stays: the tgc file itself"

	if len(items) > 0 && !deleted {
		message += ", and the bot, the Community and the groups in Telegram"
	}

	return message + "."
}
