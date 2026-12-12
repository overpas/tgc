package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	filesFolder   = ".tgc-files"
	ignoreFile    = ".gitignore"
	ignoreContent = "*\n"
	firstCopy     = 2
)

var errBadOwner = errors.New("the name of the file folder is not a plain name")

func CleanFileName(name string) string {
	name = strings.NewReplacer("\\", "/", "\x00", "").Replace(name)
	name = name[strings.LastIndex(name, "/")+1:]

	return strings.TrimLeft(strings.TrimSpace(name), ".")
}

func SaveFile(folder, owner, name string, write func(io.Writer) error) (string, error) {
	directory, err := ownerFolder(folder, owner)
	if err != nil {
		return "", err
	}

	root := filepath.Dir(directory)

	err = os.MkdirAll(root, dirMode)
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

func ownerFolder(folder, owner string) (string, error) {
	if owner == "" || owner == "." || owner == ".." || strings.ContainsAny(owner, "/\\") {
		return "", errBadOwner
	}

	return filepath.Join(folder, filesFolder, owner), nil
}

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

func RemoveFiles(folder, owner string) error {
	directory, err := ownerFolder(folder, owner)
	if err != nil {
		return err
	}

	err = os.RemoveAll(directory)
	if err != nil {
		return fmt.Errorf("remove the files of a session: %w", err)
	}

	root := filepath.Dir(directory)

	entries, err := os.ReadDir(root)
	if err == nil && len(entries) == 1 && entries[0].Name() == ignoreFile {
		err = os.RemoveAll(root)
		if err != nil {
			return fmt.Errorf("remove the folder of received files: %w", err)
		}
	}

	return nil
}

func (s Session) RunFolder() string {
	if s.WorkFolder != "" {
		return s.WorkFolder
	}

	return s.Folder
}

func RemoveSessionFiles(found Session) error {
	var failure error

	for _, owner := range []string{found.ID, found.ConversationID} {
		if owner != "" {
			failure = errors.Join(failure, RemoveFiles(found.RunFolder(), owner))
		}
	}

	return failure
}
