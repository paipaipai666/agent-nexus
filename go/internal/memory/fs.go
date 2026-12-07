package memory

import "os"

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func renameFile(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func removeFile(path string) error {
	return os.Remove(path)
}
