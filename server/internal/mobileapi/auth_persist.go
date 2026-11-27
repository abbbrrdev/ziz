package mobileapi

import "os"

// writeAuthFile flushes the encrypted snapshot before atomically replacing the
// prior file. Rename is the commit point; the temp file is private to the
// store and all writers serialize under AuthStore.mu.
func writeAuthFile(path string, data []byte) error {
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
