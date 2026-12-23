package setup

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const generatedPattern = `[a-z]{3,8}-[a-z]{3,8}-[0-9]{8}`

var generatedID = regexp.MustCompile(`^` + generatedPattern + `$`)
var managedSection = regexp.MustCompile(`\n\[(` + generatedPattern + `|poweracorn)\]\n    driver = (usbhid-ups|nutdrv_qx)\n    port = auto\n    vendorid = ([a-f0-9]{4})\n    productid = ([a-f0-9]{4})\n(?:    serial = "\^(` + serialPattern + `)\$"\n)?(?:    pollinterval = ([1235])\n)?`)

var firstWords = [...]string{"alder", "aspen", "birch", "cedar", "clover", "fern", "hazel", "juniper", "laurel", "maple", "olive", "pine", "rowan", "spruce", "willow", "yarrow"}
var secondWords = [...]string{"brook", "canyon", "cliff", "cove", "creek", "delta", "field", "grove", "hill", "island", "lake", "meadow", "ridge", "river", "shore", "valley"}

func IsIdentifier(id string) bool { return id == legacyIdentifier || generatedID.MatchString(id) }

func newIdentifier() (string, error) {
	const numbers = 100_000_000
	pick, err := rand.Int(rand.Reader, big.NewInt(int64(len(firstWords)*len(secondWords))*numbers))
	if err != nil {
		return "", err
	}
	value := pick.Int64()
	words := value / numbers
	return fmt.Sprintf("%s-%s-%08d", firstWords[words/int64(len(secondWords))], secondWords[words%int64(len(secondWords))], value%numbers), nil
}

func (s Service) checkBackups() error {
	info, err := os.Lstat(s.Backups)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != s.owner {
		return errors.New("unsafe setup backup directory")
	}
	return nil
}

// Reserve the identifier using an exclusive directory. Keep the reservation when setup fails or is reset.
func (s Service) reserveBackup(files []configFile) (string, error) {
	if err := s.checkBackups(); err != nil {
		return "", err
	}
	for range 5 {
		id, err := newIdentifier()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(s.Backups, "before-usb-"+id)
		if err := os.Mkdir(dir, 0700); os.IsExist(err) {
			continue
		} else if err != nil {
			return "", err
		}
		return id, s.writeBackup(dir, files)
	}
	return "", errors.New("could not reserve a unique NUT identifier")
}

func (s Service) writeBackup(dir string, files []configFile) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range files {
		file, err := root.OpenFile(f.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(f.data)
		if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
			return err
		}
	}
	for _, path := range []string{dir, s.Backups} {
		folder, err := os.Open(path) // #nosec G304 -- Created beneath the root-owned setup directory.
		if err != nil {
			return err
		}
		if err := errors.Join(folder.Sync(), folder.Close()); err != nil {
			return err
		}
	}
	return nil
}

func (s Service) originalFiles(files []configFile, plan usbPlan) ([][]byte, error) {
	id := plan[0].ID
	if err := s.checkBackups(); err != nil {
		return nil, err
	}
	backups, err := os.OpenRoot(s.Backups)
	if err != nil {
		return nil, err
	}
	defer backups.Close()
	match := func(dir string) [][]byte {
		info, err := backups.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != s.owner {
			return nil
		}
		ups, upsErr := s.readConfig(backups, dir+"/ups.conf")
		nut, nutErr := s.readConfig(backups, dir+"/nut.conf")
		if upsErr != nil || nutErr != nil || !factoryConfig(ups, nut) {
			return nil
		}
		expected := configuredFiles(ups, nut, plan)
		if bytes.Equal(expected[0], files[0].data) && bytes.Equal(expected[1], files[1].data) {
			return [][]byte{ups.data, nut.data}
		}
		return nil
	}
	if id != legacyIdentifier {
		if original := match("before-usb-" + id); original != nil {
			return original, nil
		}
	} else {
		// The previous installer used random directory suffixes and the single identifier "poweracorn".
		entries, err := os.ReadDir(s.Backups)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			suffix, ok := strings.CutPrefix(entry.Name(), "before-usb-")
			if ok && entry.IsDir() && !generatedID.MatchString(suffix) {
				if original := match(entry.Name()); original != nil {
					return original, nil
				}
			}
		}
	}
	return nil, errors.New("no matching pre-setup backup")
}
