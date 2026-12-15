package age

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"charm.land/log/v2"
	"filippo.io/age"
	"github.com/BurntSushi/toml"
	"primamateria.systems/materia/pkg/attributes"
)

type AgeStore struct {
	identities    []age.Identity
	vaultfiles    []string
	generalVaults []string
	loadAllVaults bool
}

func NewAgeStore(c Config, sourceDir string) (*AgeStore, error) {
	err := c.Validate()
	if err != nil {
		return nil, err
	}
	var a AgeStore
	ifile, err := os.Open(c.IdentPath)
	if err != nil {
		return nil, err
	}
	idents, err := age.ParseIdentities(ifile)
	if err != nil {
		return nil, err
	}
	if len(idents) == 0 {
		return nil, errors.New("need at least one identity")
	}
	a.identities = idents
	if len(c.GeneralVaults) == 0 {
		c.GeneralVaults = []string{"vault.age", "attributes.age"}
	}
	a.generalVaults = c.GeneralVaults
	err = filepath.WalkDir(filepath.Join(sourceDir, c.BaseDir), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			return nil
		}
		if filepath.Ext(path) == ".age" {
			a.vaultfiles = append(a.vaultfiles, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (a *AgeStore) Lookup(ctx context.Context, f attributes.AttributesFilter) (map[string]any, error) {
	results := make(map[string]any)
	var files []string
	var err error
	if a.loadAllVaults {
		files = a.vaultfiles
	} else {
		files, err = attributes.SortedVaultFiles(ctx, f, a.vaultfiles, a.generalVaults)
		if err != nil {
			return nil, fmt.Errorf("can't prepare vault file list: %w", err)
		}
	}
	for _, v := range files {
		var attrs attributes.AttributeVault
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		file, err := os.Open(v)
		if err != nil {
			return nil, err
		}
		defer func() { _ = file.Close() }()
		decrypted, err := age.Decrypt(file, a.identities...)
		if err != nil {
			return nil, fmt.Errorf("unable to decrypt age file %v: %w", v, err)
		}
		buf := new(bytes.Buffer)
		_, err = buf.ReadFrom(decrypted)
		if err != nil {
			return nil, err
		}
		err = toml.Unmarshal(buf.Bytes(), &attrs)
		if err != nil {
			return nil, err
		}
		attributes.ExtractVaultAttributes(results, attrs, f)
	}
	return results, nil
}

func (a AgeStore) ID() string {
	h := sha256.New()
	for _, s := range append(a.generalVaults, a.vaultfiles...) {
		_, err := io.WriteString(h, s)
		if err != nil {
			log.Warn("unable to write hash for sops store ID: %w", err)
			break
		}
	}
	hash := hex.EncodeToString(h.Sum(nil))
	return fmt.Sprintf("age-%v", hash)
}
