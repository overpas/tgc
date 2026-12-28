package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/bot"
	"github.com/overpas/tgc/internal/provision"
	"github.com/overpas/tgc/internal/reconcile"
	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/speech"
	"github.com/overpas/tgc/internal/store"
)

type notice string

func (n notice) Error() string {
	return string(n)
}

const (
	errNotSetUp notice = "tgc is not set up. Run tgc setup first."
	errRunning  notice = "tgc already runs. Stop the other tgc first."
	errToken    notice = "Telegram refuses the bot token. Check the bot in BotFather, " +
		"then run tgc setup again."
	errTaken notice = "Another program reads the updates of this bot. Stop it, then run tgc again."
)

const (
	lockTries = 5
	lockWait  = 250 * time.Millisecond
)

type runConfig struct {
	dir      store.Dir
	state    store.State
	settings store.Settings
	token    string
	signIn   []byte
	home     string
}

func loadState(dir store.Dir) (store.State, error) {
	state, found, err := dir.LoadState()
	if err != nil {
		return store.State{}, fmt.Errorf("read the state: %w", err)
	}

	if !found || state.CommunityChannelID == 0 {
		return store.State{}, errNotSetUp
	}

	return state, nil
}

func checkSetUp(secrets *secret.Store, dir store.Dir) error {
	_, err := loadState(dir)
	if err != nil {
		return err
	}

	signedIn, token, err := storedSecrets(secrets)
	if err != nil {
		return err
	}

	if !token || !signedIn {
		return errNotSetUp
	}

	return nil
}

func prepare(secrets *secret.Store, dir store.Dir) (runConfig, error) {
	state, err := loadState(dir)
	if err != nil {
		return runConfig{}, err
	}

	token, tokenFound, err := readSecret(secrets, secret.BotToken)
	if err != nil {
		return runConfig{}, err
	}

	signIn, signInFound, err := readSecret(secrets, secret.AccountSession)
	if err != nil {
		return runConfig{}, err
	}

	if !tokenFound || !signInFound {
		return runConfig{}, errNotSetUp
	}

	settings, err := dir.LoadSettings()
	if err != nil {
		return runConfig{}, fmt.Errorf("read the settings: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return runConfig{}, fmt.Errorf("find the home folder: %w", err)
	}

	return runConfig{
		dir: dir, state: state, settings: settings, token: string(token), signIn: signIn, home: home,
	}, nil
}

func run(ctx context.Context, term terminal) error {
	secrets := new(secret.Store)

	inBackground := background.TakeBackgroundMarker()

	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	if !inBackground {
		mode, modeErr := currentMode(ctx, dir)
		if modeErr != nil {
			return modeErr
		}

		if mode == modeBackground {
			return say(term, "tgc runs in the background. Run tgc stop to let it run in this terminal.")
		}
	}

	err = runTgc(ctx, term, secrets, dir, inBackground)
	if inBackground {
		return endInBackground(ctx, term, dir, err)
	}

	found, isProblem := ownerProblem(err)
	if isProblem && found.terminalNotice != nil {
		return found.terminalNotice
	}

	return err
}

func runTgc(
	ctx context.Context, term terminal, secrets *secret.Store, dir store.Dir, inBackground bool,
) error {
	prepared, err := prepare(secrets, dir)
	if err != nil {
		return err
	}

	lock, err := lockRun(ctx, dir, inBackground)
	if err != nil {
		return err
	}

	defer func() { _ = lock.Release() }()

	options, err := accountOptions(ctx, term)
	if err != nil {
		return err
	}

	options.AnswerWait = 0
	options.KnownSignIn = prepared.signIn

	err = dir.SaveRun(store.Run{StartedAt: time.Now(), Problem: "", SecretsUnread: false})
	if err != nil {
		return fmt.Errorf("write the run file: %w", err)
	}

	if inBackground {
		_ = background.TrimLog(prepared.home)
	}

	err = provision.Run(
		ctx, secrets, options,
		func(ctx context.Context, account provision.Account) error {
			return serve(ctx, term, prepared, account)
		},
	)
	if err != nil {
		return fmt.Errorf("tgc failed: %w", err)
	}

	return nil
}

func lockRun(ctx context.Context, dir store.Dir, inBackground bool) (*store.Lock, error) {
	tries := 1
	if inBackground {
		tries = lockTries
	}

	return lockWithRetry(ctx, dir, tries, lockWait)
}

func lockWithRetry(
	ctx context.Context, dir store.Dir, tries int, wait time.Duration,
) (*store.Lock, error) {
	for attempt := 1; ; attempt++ {
		lock, err := dir.Lock()
		if !errors.Is(err, store.ErrLocked) {
			if err != nil {
				return nil, fmt.Errorf("lock tgc: %w", err)
			}

			return lock, nil
		}

		if attempt >= tries {
			return nil, errRunning
		}

		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for the lock of tgc: %w", ctx.Err())
		}
	}
}

func endInBackground(ctx context.Context, term terminal, dir store.Dir, err error) error {
	if err == nil {
		return nil
	}

	found, isProblem := backgroundProblem(err)
	if !isProblem {
		return err
	}

	_, _ = fmt.Fprintln(term.stdout, found.text())

	_ = recordProblem(dir, err, found)

	_ = background.Notify(context.WithoutCancel(ctx), found.text())

	return nil
}

func recordProblem(dir store.Dir, cause error, found problem) error {
	record := dir.RecordProblem
	if errors.Is(cause, secret.ErrRefused) || errors.Is(cause, secret.ErrStillLocked) {
		record = dir.RecordUnreadSecrets
	}

	err := record(found.advice())
	if err != nil {
		return fmt.Errorf("record the problem: %w", err)
	}

	return nil
}

func serve(
	ctx context.Context, term terminal, prepared runConfig, account provision.Account,
) error {
	_, _ = fmt.Fprintf(
		term.stdout, "tgc runs.\nMain chat: https://t.me/%s\nPress Ctrl+C to stop.\n",
		prepared.state.BotUserName,
	)

	link := openDesk(ctx, term, prepared)
	defer link.stop()

	ownerMessages := make(chan string)
	checkCtx, stopChecking := context.WithCancel(ctx)

	var checking sync.WaitGroup

	checking.Go(func() { watchReleases(checkCtx, term, prepared.dir, ownerMessages) })

	engine := speech.New(prepared.dir.VoicePath())

	err := engine.Clean()
	if err != nil {
		term.notify(err.Error())
	}

	err = reconcile.Run(ctx, reconcile.Options{
		Bot:             bot.New(bot.APIBase(), prepared.token, prepared.state.OwnerID, term.notify),
		Account:         account,
		SaveState:       prepared.dir.SaveState,
		State:           prepared.state,
		Settings:        prepared.settings,
		Home:            prepared.home,
		AssistantFolder: prepared.dir.Path(),
		Out:             term.stdout,
		DeskEvents:      link.events,
		DeskAlive:       link.alive,
		DeskSessions:    link.sessions,
		DeskHandOver:    link.handOver,
		DeskAllow:       link.allow,
		DeskRefuse:      link.refuse,
		FileRequests:    link.files,
		DeskRelease:     link.release,
		DeskAnswer:      link.answer,
		DeskApprove:     link.approve,
		DeskRevise:      link.revise,
		OwnerMessages:   ownerMessages,
		SettingsFiles:   prepared.dir,
		SpeechEngine:    engine,
	})

	stopChecking()
	checking.Wait()

	if err != nil {
		return fmt.Errorf("run the loop: %w", err)
	}

	_, _ = fmt.Fprintln(term.stdout, "tgc stopped.")

	return nil
}
