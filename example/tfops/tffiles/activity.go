package tffiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"go.temporal.io/sdk/temporal"
)

type CopyInput struct {
	SourcePath string
	DestPath   string
}

type CopyOutput struct {
	Files []string
}

type CopyFilesInput struct {
	SourcePath string
	DestPath   string
	Files      []string // noms de fichiers (sans chemin) relatifs à SourcePath
}

type Activities struct{}

// FindTerraformFiles liste les *.tfstate et *.tfvars à la racine de sourcePath.
// Un .tfstate est obligatoire, les .tfvars sont optionnels.
func (a *Activities) FindTerraformFiles(_ context.Context, sourcePath string) ([]string, error) {
	if sourcePath == "" {
		return nil, nonRetryable(errors.New("sourcePath is required"))
	}
	entries, err := os.ReadDir(sourcePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nonRetryable(err)
		}
		return nil, err
	}

	var files []string
	hasState := false
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		switch filepath.Ext(e.Name()) {
		case ".tfstate":
			hasState = true
			files = append(files, e.Name())
		case ".tfvars":
			files = append(files, e.Name())
		}
	}
	if !hasState {
		return nil, nonRetryable(fmt.Errorf("no .tfstate file found in %s", sourcePath))
	}
	return files, nil
}

// CopyFiles copie les fichiers vers DestPath (créé si besoin).
// Chaque copie passe par un fichier temporaire + rename : pas de fichier à moitié écrit.
func (a *Activities) CopyFiles(ctx context.Context, in CopyFilesInput) ([]string, error) {
	if err := validateCopy(in); err != nil {
		return nil, nonRetryable(err)
	}
	if err := os.MkdirAll(in.DestPath, 0o750); err != nil {
		return nil, err
	}
	for _, name := range in.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := copyFile(filepath.Join(in.SourcePath, name), filepath.Join(in.DestPath, name)); err != nil {
			return nil, err
		}
	}
	return in.Files, nil
}

func validateCopy(in CopyFilesInput) error {
	if in.SourcePath == "" || in.DestPath == "" {
		return errors.New("sourcePath and destPath are required")
	}
	if filepath.Clean(in.SourcePath) == filepath.Clean(in.DestPath) {
		return errors.New("sourcePath and destPath must be different")
	}
	for _, name := range in.Files {
		if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
			return fmt.Errorf("invalid file name %q", name)
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // sans effet si le rename a réussi

	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func nonRetryable(err error) error {
	return temporal.NewNonRetryableApplicationError(err.Error(), "InvalidInput", err)
}
