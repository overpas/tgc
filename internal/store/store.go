package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	stateVersion     = 2
	firstVersion     = 1
	stateFile        = "state.json"
	settingsFile     = "settings"
	lockFile         = "lock"
	runFile          = "run.json"
	releaseCheckFile = "update.json"
	socketFile       = "hook.sock"
	promptSocketFile = "prompt.sock"
	addOnFolder      = "addon"
	dirMode          = 0o700
	fileMode         = 0o600
	minFolders       = 1
	maxFolders       = 100
	defaultFolders   = 10
	foldersName      = "folders"
	keepDaysName     = "keep days"
	keepNever        = "never"
	minKeepDays      = 1
	maxKeepDays      = 365
	defaultKeep      = 14
	maxPictureMiB    = 10
	bytesInMiB       = 1 << 20
	maxPictureBytes  = maxPictureMiB * bytesInMiB
	pictureJPEGFile  = "picture.jpg"
	picturePNGFile   = "picture.png"
)

var (
	errUnknownVersion = errors.New("unknown state version")
	ErrLocked         = errors.New("tgc already runs")
	errSetting        = errors.New("invalid setting")
	errNotPicture     = errors.New("the picture file is not a JPEG or a PNG image")
	errPictureSize    = errors.New("the picture file is too large")
	errPictureLink    = errors.New("the picture file is a link")
)

type SettingError struct {
	Detail string
}

func (e SettingError) Error() string {
	return errSetting.Error() + ": " + e.Detail
}

type Group struct {
	ChannelID  int64 `json:"channelId"`
	AccessHash int64 `json:"accessHash"`
	BotAdded   bool  `json:"botAdded"`
}

type Project struct {
	Group  Group `json:"group"`
	Linked bool  `json:"linked"`
}

type SessionStatus string

const (
	StatusOpen   SessionStatus = "open"
	StatusPaused SessionStatus = "paused"
	StatusEnded  SessionStatus = "ended"
)

type Session struct {
	ID                string        `json:"id"`
	Folder            string        `json:"folder"`
	ChatID            int64         `json:"chatId"`
	ThreadID          int64         `json:"threadId"`
	TopicName         string        `json:"topicName"`
	Status            SessionStatus `json:"status"`
	StartedAt         time.Time     `json:"startedAt"`
	EndedAt           time.Time     `json:"endedAt"`
	ProcessID         int           `json:"processId"`
	ProgressMessageID int64         `json:"progressMessageId"`
	Prompted          bool          `json:"prompted"`
	Desk              bool          `json:"desk,omitempty"`
	ConversationID    string        `json:"conversationId,omitempty"`
	WorkFolder        string        `json:"workFolder,omitempty"`
}

func (s Session) RunFolder() string {
	if s.WorkFolder != "" {
		return s.WorkFolder
	}

	return s.Folder
}

type State struct {
	Version             int                `json:"version"`
	OwnerID             int64              `json:"ownerId"`
	BotUserName         string             `json:"botUserName"`
	CommunityChannelID  int64              `json:"communityChannelId"`
	CommunityAccessHash int64              `json:"communityAccessHash,omitempty"`
	Group               Group              `json:"group"`
	MainLinked          bool               `json:"mainLinked"`
	Projects            map[string]Project `json:"projects"`
	Sessions            []Session          `json:"sessions"`
}

type Settings struct {
	Folders     int
	KeepDays    int
	KeepForever bool
}

func (s *Settings) DeletionDay(ended time.Time) (time.Time, bool) {
	if s.KeepForever {
		return time.Time{}, false
	}

	return ended.AddDate(0, 0, s.KeepDays), true
}

type Run struct {
	StartedAt time.Time `json:"startedAt"`
	Problem   string    `json:"problem"`
}

type ReleaseCheck struct {
	Latest   string `json:"latest"`
	Notified string `json:"notified"`
}

type Picture struct {
	Name string
	Data []byte
}

type Dir struct {
	path string
}

type Lock struct {
	file *os.File
}

func Open() (Dir, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Dir{}, fmt.Errorf("find the application support folder: %w", err)
	}

	return Dir{path: filepath.Join(base, "tgc")}, nil
}

func pictureFiles() []string {
	return []string{pictureJPEGFile, picturePNGFile}
}

func (d Dir) LoadPicture() (Picture, bool, error) {
	root, err := os.OpenRoot(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return Picture{Name: "", Data: nil}, false, nil
	}

	if err != nil {
		return Picture{Name: "", Data: nil}, false, fmt.Errorf("open the folder of tgc: %w", err)
	}

	defer func() { _ = root.Close() }()

	for _, name := range pictureFiles() {
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return Picture{Name: "", Data: nil}, false, fmt.Errorf("read %s: %w", name, err)
		}

		if info.Mode()&os.ModeSymlink != 0 {
			return Picture{Name: "", Data: nil}, false, fmt.Errorf(
				"%s: %w (copy the file into the tgc folder, do not link it)", name, errPictureLink,
			)
		}

		if info.Size() > maxPictureBytes {
			return Picture{Name: "", Data: nil}, false, fmt.Errorf(
				"%s: %w (the limit is %d MiB)", name, errPictureSize, maxPictureMiB,
			)
		}

		data, err := root.ReadFile(name)
		if err != nil {
			return Picture{Name: "", Data: nil}, false, fmt.Errorf("read %s: %w", name, err)
		}

		kind := http.DetectContentType(data)
		if kind != "image/jpeg" && kind != "image/png" {
			return Picture{Name: "", Data: nil}, false, fmt.Errorf("%s: %w", name, errNotPicture)
		}

		return Picture{Name: name, Data: data}, true, nil
	}

	return Picture{Name: "", Data: nil}, false, nil
}

func (d Dir) SocketPath() string {
	return filepath.Join(d.path, socketFile)
}

func (d Dir) PromptSocketPath() string {
	return filepath.Join(d.path, promptSocketFile)
}

func (d Dir) AddOnPath() string {
	return filepath.Join(d.path, addOnFolder)
}

func (d Dir) LoadState() (State, bool, error) {
	data, err := os.ReadFile(filepath.Join(d.path, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		var state State

		state.Projects = map[string]Project{}

		return state, false, nil
	}

	if err != nil {
		return State{}, false, fmt.Errorf("read the state: %w", err)
	}

	var state State

	err = json.Unmarshal(data, &state)
	if err != nil {
		return State{}, false, fmt.Errorf("parse the state: %w", err)
	}

	if state.Version != stateVersion && state.Version != firstVersion {
		return State{}, false, fmt.Errorf("%w: %d", errUnknownVersion, state.Version)
	}

	if state.Projects == nil {
		state.Projects = map[string]Project{}
	}

	return state, true, nil
}

func (d Dir) SaveState(state State) error {
	state.Version = stateVersion

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the state: %w", err)
	}

	return d.writeAtomic(stateFile, append(data, '\n'))
}

func (d Dir) LoadRun() (Run, error) {
	data, err := os.ReadFile(filepath.Join(d.path, runFile))
	if errors.Is(err, os.ErrNotExist) {
		return Run{StartedAt: time.Time{}, Problem: ""}, nil
	}

	if err != nil {
		return Run{}, fmt.Errorf("read the run file: %w", err)
	}

	var run Run

	err = json.Unmarshal(data, &run)
	if err != nil {
		return Run{}, fmt.Errorf("parse the run file: %w", err)
	}

	return run, nil
}

func (d Dir) RecordProblem(reason string) error {
	run, err := d.LoadRun()
	if err != nil {
		return err
	}

	run.Problem = reason

	return d.SaveRun(run)
}

func (d Dir) SaveRun(run Run) error {
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the run file: %w", err)
	}

	return d.writeAtomic(runFile, append(data, '\n'))
}

func (d Dir) LoadReleaseCheck() (ReleaseCheck, error) {
	data, err := os.ReadFile(filepath.Join(d.path, releaseCheckFile))
	if errors.Is(err, os.ErrNotExist) {
		return ReleaseCheck{Latest: "", Notified: ""}, nil
	}

	if err != nil {
		return ReleaseCheck{}, fmt.Errorf("read the release check file: %w", err)
	}

	var check ReleaseCheck

	err = json.Unmarshal(data, &check)
	if err != nil {
		return ReleaseCheck{}, fmt.Errorf("parse the release check file: %w", err)
	}

	return check, nil
}

func (d Dir) SaveReleaseCheck(check ReleaseCheck) error {
	data, err := json.MarshalIndent(check, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the release check file: %w", err)
	}

	return d.writeAtomic(releaseCheckFile, append(data, '\n'))
}

func (d Dir) Remove() error {
	err := os.RemoveAll(d.path)
	if err != nil {
		return fmt.Errorf("delete the folder of tgc: %w", err)
	}

	return nil
}

func (d Dir) LoadSettings() (Settings, error) {
	settings := Settings{Folders: defaultFolders, KeepDays: defaultKeep, KeepForever: false}

	data, err := os.ReadFile(filepath.Join(d.path, settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}

	if err != nil {
		return Settings{}, fmt.Errorf("read the settings: %w", err)
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		name, value, found := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)

		if !found {
			return Settings{}, SettingError{Detail: fmt.Sprintf("unknown line %q", line)}
		}

		err = settings.apply(name, value)
		if err != nil {
			return Settings{}, err
		}
	}

	return settings, nil
}

func (s *Settings) apply(name, value string) error {
	switch name {
	case foldersName:
		folders, err := strconv.Atoi(value)
		if err != nil || folders < minFolders || folders > maxFolders {
			return SettingError{Detail: fmt.Sprintf(
				"%s must be a whole number from %d to %d, not %q",
				foldersName, minFolders, maxFolders, value,
			)}
		}

		s.Folders = folders
	case keepDaysName:
		if value == keepNever {
			s.KeepForever = true

			return nil
		}

		days, err := strconv.Atoi(value)
		if err != nil || days < minKeepDays || days > maxKeepDays {
			return SettingError{Detail: fmt.Sprintf(
				"%s must be a whole number from %d to %d, or %s, not %q",
				keepDaysName, minKeepDays, maxKeepDays, keepNever, value,
			)}
		}

		s.KeepDays = days
		s.KeepForever = false
	default:
		return SettingError{Detail: fmt.Sprintf("unknown line %q", name+": "+value)}
	}

	return nil
}

func (d Dir) EnsureSettings() error {
	_, err := os.Stat(filepath.Join(d.path, settingsFile))
	if err == nil {
		return nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check the settings: %w", err)
	}

	return d.writeAtomic(settingsFile, []byte(foldersName+": "+strconv.Itoa(defaultFolders)+"\n"))
}

func (d Dir) Lock() (*Lock, error) {
	err := d.make()
	if err != nil {
		return nil, err
	}

	file, err := os.OpenFile(filepath.Join(d.path, lockFile), os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("open the lock file: %w", err)
	}

	return flock(file)
}

func (d Dir) Locked() (bool, error) {
	file, err := os.OpenFile(filepath.Join(d.path, lockFile), os.O_RDWR, fileMode)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("open the lock file: %w", err)
	}

	lock, err := flock(file)
	if errors.Is(err, ErrLocked) {
		return true, nil
	}

	if err != nil {
		return false, err
	}

	return false, lock.Release()
}

func flock(file *os.File) (*Lock, error) {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		_ = file.Close()

		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}

		return nil, fmt.Errorf("lock the lock file: %w", err)
	}

	return &Lock{file: file}, nil
}

func (l *Lock) Release() error {
	err := l.file.Close()
	if err != nil {
		return fmt.Errorf("release the lock: %w", err)
	}

	return nil
}

func (d Dir) make() error {
	err := os.MkdirAll(d.path, dirMode)
	if err != nil {
		return fmt.Errorf("make the folder of tgc: %w", err)
	}

	return nil
}

func (d Dir) writeAtomic(name string, data []byte) error {
	err := d.make()
	if err != nil {
		return err
	}

	return WriteFileAtomic(filepath.Join(d.path, name), data, fileMode)
}

func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("make a temporary file: %w", err)
	}

	_, err = temp.Write(data)
	if err == nil {
		err = temp.Chmod(mode)
	}

	if err == nil {
		err = temp.Sync()
	}

	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}

	if err == nil {
		err = os.Rename(temp.Name(), path)
	}

	if err != nil {
		_ = os.Remove(temp.Name())

		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}

	return nil
}
