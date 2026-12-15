package jsonstore

import "io/fs"

// RegularFile confirms the file type without following symlinks. Type zero
// can also mean the directory listing did not report a type.
func RegularFile(entry fs.DirEntry) (bool, error) {
	if entry.Type() != 0 {
		return false, nil
	}
	info, err := entry.Info()
	return err == nil && info.Mode().IsRegular(), err
}
