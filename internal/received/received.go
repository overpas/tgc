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
	prepareTries  = 3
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

	var (
		file *os.File
		path string
		err  error
	)

	for range prepareTries {
		file, path, err = prepare(folder, sessionFolder(found), name)
		if err == nil {
			break
		}
	}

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

func prepare(folder, session, name string) (*os.File, string, error) {
	root := filepath.Join(folder, filesFolder)
	directory := filepath.Join(root, session)

	err := os.MkdirAll(directory, dirMode)
	if err != nil {
		return nil, "", fmt.Errorf("make the folder of the session files: %w", err)
	}

	err = writeIgnoreFile(root)
	if err != nil {
		return nil, "", err
	}

	return createUnique(directory, name)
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

	for _, path := range paths {
		directory := filepath.Dir(path)

		_ = os.Remove(directory)

		_ = removeEmptyRoot(filepath.Dir(directory))
	}
}

func RemoveSession(found store.Session, folders []string) error {
	directories := slices.Clone(folders)

	for _, folder := range []string{found.WorkFolder, found.Folder} {
		directory := filepath.Join(folder, filesFolder, sessionFolder(found))
		if folder != "" && !slices.Contains(directories, directory) {
			directories = append(directories, directory)
		}
	}

	var failure error

	for _, directory := range directories {
		failure = errors.Join(failure, removeDirectory(directory))
	}

	return failure
}

func RemoveAll(found store.Session) error {
	var failure error

	for _, folder := range []string{found.WorkFolder, found.Folder} {
		if folder == "" {
			continue
		}

		err := os.RemoveAll(filepath.Join(folder, filesFolder))
		if err != nil {
			failure = errors.Join(failure, fmt.Errorf("remove the folder of received files: %w", err))
		}
	}

	return failure
}

func removeDirectory(directory string) error {
	err := os.RemoveAll(directory)
	if err != nil {
		return fmt.Errorf("remove the files of a session: %w", err)
	}

	return removeEmptyRoot(filepath.Dir(directory))
}

func removeEmptyRoot(root string) error {
	if filepath.Base(root) != filesFolder {
		return nil
	}

	entries, err := os.ReadDir(root)
	if err == nil && len(entries) == 1 && entries[0].Name() == ignoreFile {
		return dropRoot(root)
	}

	return nil
}

func dropRoot(root string) error {
	err := os.Remove(filepath.Join(root, ignoreFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the ignore file of received files: %w", err)
	}

	err = os.Remove(root)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return writeIgnoreFile(root)
}
