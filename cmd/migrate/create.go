package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Reserve a version before writing either file. Concurrent creators cannot reuse it.
func scaffold(dir, name string) error {
	if !regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$").MatchString(name) {
		return errors.New("use name=lower_case_identifier")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	version := 0
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".sql" {
			continue
		}
		n, _, ok := strings.Cut(f.Name(), "_")
		v, e := strconv.Atoi(n)
		if !ok || e != nil || v < 1 || v >= 999999 {
			return errors.New("invalid or exhausted migration numbering")
		}
		version = max(version, v)
	}
	base := filepath.Join(dir, fmt.Sprintf("%06d", version+1))
	if err = os.Mkdir(base+".lock", 0700); err != nil {
		return err
	}
	defer os.Remove(base + ".lock")
	matches, err := filepath.Glob(base + "_*.sql")
	if err != nil || len(matches) > 0 {
		return errors.New("migration version already reserved")
	}
	for _, side := range []string{"up", "down"} {
		f, err := os.OpenFile(base+"_"+name+"."+side+".sql", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
	}
	return nil
}
