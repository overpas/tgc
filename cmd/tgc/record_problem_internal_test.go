package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/overpas/tgc/internal/secret"
	"github.com/overpas/tgc/internal/store"
)

func TestRecordProblemMarksEachFailedReadOfTheSecrets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cases := []struct {
		name  string
		cause error
		want  bool
	}{
		{name: "a refused read", cause: fmt.Errorf("read: %w", secret.ErrRefused), want: true},
		{name: "a locked store", cause: fmt.Errorf("read: %w", secret.ErrStillLocked), want: true},
		{name: "another problem", cause: errNotSetUp, want: false},
	}

	for _, testCase := range cases {
		dir, openErr := store.Open()
		found, _ := ownerProblem(testCase.cause)

		recordErr := recordProblem(dir, testCase.cause, found)

		record, loadErr := dir.LoadRun()
		err := errors.Join(openErr, recordErr, loadErr)

		if err != nil || record.SecretsUnread != testCase.want || record.Problem != found.advice() {
			t.Fatalf("%s: LoadRun() = %+v, %v, want SecretsUnread %v",
				testCase.name, record, err, testCase.want)
		}
	}
}
