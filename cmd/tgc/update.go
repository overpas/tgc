package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/overpas/tgc/internal/background"
	"github.com/overpas/tgc/internal/release"
	"github.com/overpas/tgc/internal/store"
)

const (
	finishUpdateVerb         = "finish-update"
	newFilePrefix            = ".tgc.new."
	oldFilePrefix            = ".tgc.old."
	finishStopWait           = time.Minute
	errTerminalUpdate notice = "tgc runs in a terminal. Stop it with Ctrl+C first, " +
		"then run tgc update again."
	errDevUpdate notice = "This tgc is a build from the source. " +
		"Build it from the source again to update it."
)

type updatePlan struct {
	target string
	fresh  string
	backup string
	latest string
}

func update(ctx context.Context, term terminal) error {
	if version == devVersion {
		return errDevUpdate
	}

	dir, err := store.Open()
	if err != nil {
		return fmt.Errorf("open the folder of tgc: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}

	agent, err := ownAgent(ctx, home)
	if err != nil {
		return err
	}

	err = refuseTerminal(ctx, dir, errTerminalUpdate)
	if err != nil {
		return err
	}

	source := release.Default(ctx)

	latest, err := source.Latest(ctx)
	if err != nil {
		return fmt.Errorf("look for the latest version: %w", err)
	}

	newer, err := release.Newer(latest, version)
	if err != nil {
		return fmt.Errorf("compare the versions: %w", err)
	}

	if !newer {
		return say(term, "tgc "+version+" is the latest version.")
	}

	err = say(term, "Updating tgc from "+version+" to "+latest+".")
	if err != nil {
		return err
	}

	plan := newUpdatePlan(agent.Program, latest)

	defer func() { _ = os.Remove(plan.fresh) }()

	err = source.Fetch(ctx, latest, plan.fresh)
	if err != nil {
		return fmt.Errorf("download the new tgc: %w", err)
	}

	return replaceAndFinish(ctx, term, dir, home, plan)
}

func ownAgent(ctx context.Context, home string) (background.Agent, error) {
	agent, err := checkAgent(ctx, home)
	if err != nil {
		return agent, err
	}

	self, err := executablePath()
	if err != nil {
		return agent, err
	}

	if self != agent.Program {
		return agent, notice("This tgc is not the file that starts at login (" + agent.Program +
			"). Run tgc update with that file.")
	}

	return agent, nil
}

func newUpdatePlan(target, latest string) updatePlan {
	pid := strconv.Itoa(os.Getpid())
	folder := filepath.Dir(target)

	return updatePlan{
		target: target,
		fresh:  filepath.Join(folder, newFilePrefix+pid),
		backup: filepath.Join(folder, oldFilePrefix+pid),
		latest: latest,
	}
}

func replaceAndFinish(
	ctx context.Context, term terminal, dir store.Dir, home string, plan updatePlan,
) error {
	lock, wasLoaded, err := stopAndLock(ctx, term, dir, home, errTerminalUpdate)
	if err != nil {
		return err
	}

	err = swapFiles(plan)

	_ = lock.Release()

	if err != nil {
		return restoreBackground(ctx, term, home, wasLoaded, err)
	}

	err = runFinish(ctx, term, plan.target)
	if err != nil {
		return rollBack(ctx, term, home, plan, wasLoaded, err)
	}

	_ = os.Remove(plan.backup)

	return say(term, "tgc is updated to "+plan.latest+".")
}

func swapFiles(plan updatePlan) error {
	err := os.Rename(plan.target, plan.backup)
	if err != nil {
		return fmt.Errorf("move the old tgc away: %w", err)
	}

	err = os.Rename(plan.fresh, plan.target)
	if err != nil {
		return errors.Join(
			fmt.Errorf("put the new tgc in place: %w", err), os.Rename(plan.backup, plan.target),
		)
	}

	return nil
}

func runFinish(ctx context.Context, term terminal, target string) error {
	command := exec.CommandContext(ctx, target, finishUpdateVerb)
	command.Stdin = nil
	command.Cancel = func() error { return command.Process.Signal(os.Interrupt) }
	command.WaitDelay = finishStopWait
	command.Stdout = term.stdout
	command.Stderr = term.stderr

	err := command.Run()
	if err != nil {
		return fmt.Errorf("finish the update with the new tgc: %w", err)
	}

	return nil
}

func rollBack(
	ctx context.Context, term terminal, home string, plan updatePlan, wasLoaded bool, cause error,
) error {
	_ = background.Unload(context.WithoutCancel(ctx))

	err := os.Rename(plan.backup, plan.target)
	if err != nil {
		return errors.Join(
			cause,
			fmt.Errorf("put the old tgc back: %w", err),
			notice("The old tgc is the file "+plan.backup+". Move it to "+plan.target+"."),
		)
	}

	back := notice("The old tgc is back. Run tgc update again.")

	return restoreBackground(ctx, term, home, wasLoaded, errors.Join(cause, back))
}
