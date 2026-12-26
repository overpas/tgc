package systemprogram

import "os"

func IsFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && !info.IsDir()
}

func Find(name string) (string, bool) {
	for _, path := range []string{"/usr/bin/" + name, "/bin/" + name} {
		if IsFile(path) {
			return path, true
		}
	}

	return "", false
}
