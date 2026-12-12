package received

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/overpas/tgc/internal/store"
)

const (
	filesFolder   = ".tgc-files"
	ignoreFile    = ".gitignore"
	ignoreContent = "*\n"
	firstCopy     = 2
	dirMode       = 0o700
	fileMode      = 0o600
)

func CleanName(name string) string {
	name = strings.NewReplacer("\\", "/", "\x00", "").Replace(name)
	name = name[strings.LastIndex(name, "/")+1:]

	return strings.TrimLeft(strings.TrimSpace(name), ".")
}

func sessionFolder(found store.Session) string {
	return strconv.FormatInt(found.ChatID, 10) + "_" + strconv.FormatInt(found.ThreadID, 10)
}

func Save(found store.Session, name string, write func(io.Writer) error) (string, error) {
	folder := found.RunFolder()
	if folder == "" {
		return "", errNoFolder
	}

	root := filepath.Join(folder, filesFolder)
	directory := filepath.Join(root, sessionFolder(found))

	err := os.MkdirAll(root, dirMode)
	if err != nil {
		return "", fmt.Errorf("make the folder of received files: %w", err)
	}

	err = writeIgnoreFile(root)
	if err != nil {
		return "", err
	}

	err = os.MkdirAll(directory, dirMode)
	if err != nil {
		return "", fmt.Errorf("make the folder of the session files: %w", err)
	}

	file, path, err := createUnique(directory, name)
	if err != nil {
		return "", err
	}

	err = write(file)
	if err == nil {
		err = file.Close()
	} else {
		_ = file.Close()
	}

	if err != nil {
		_ = os.Remove(path)

		return "", fmt.Errorf("save the file: %w", err)
	}

	return path, nil
}

var errNoFolder = errors.New("the session has no folder")

func writeIgnoreFile(root string) error {
	path := filepath.Join(root, ignoreFile)

	_, err := os.Stat(path)
	if err == nil {
		return nil
	}

	err = os.WriteFile(path, []byte(ignoreContent), fileMode)
	if err != nil {
		return fmt.Errorf("write the ignore file of received files: %w", err)
	}

	return nil
}

func createUnique(directory, name string) (*os.File, string, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, "", fmt.Errorf("open the folder of the session files: %w", err)
	}

	defer func() { _ = root.Close() }()

	extension := filepath.Ext(name)
	stem := strings.TrimSuffix(name, extension)

	for copyNumber := 1; ; copyNumber++ {
		candidate := name
		if copyNumber >= firstCopy {
			candidate = stem + " (" + strconv.Itoa(copyNumber) + ")" + extension
		}

		file, err := root.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
		if err == nil {
			return file, filepath.Join(directory, candidate), nil
		}

		if !errors.Is(err, fs.ErrExist) {
			return nil, "", fmt.Errorf("create the file: %w", err)
		}
	}
}

func Discard(paths []string) {
	for _, path := range paths {
		_ = os.Remove(path)
	}
}

func RemoveSession(found store.Session) error {
	var failure error

	folders := []string{found.RunFolder(), found.WorkFolder, found.Folder}
	for index, folder := range folders {
		if folder != "" && !slices.Contains(folders[:index], folder) {
			failure = errors.Join(failure, removeFolder(folder, sessionFolder(found)))
		}
	}

	return failure
}

func removeFolder(folder, name string) error {
	root := filepath.Join(folder, filesFolder)

	err := os.RemoveAll(filepath.Join(root, name))
	if err != nil {
		return fmt.Errorf("remove the files of a session: %w", err)
	}

	entries, err := os.ReadDir(root)
	if err == nil && len(entries) == 1 && entries[0].Name() == ignoreFile {
		err = os.RemoveAll(root)
		if err != nil {
			return fmt.Errorf("remove the folder of received files: %w", err)
		}
	}

	return nil
}
