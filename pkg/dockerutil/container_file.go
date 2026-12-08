package dockerutil

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path"

	"github.com/moby/moby/client"
)

// ReadContainerFile returns a regular file from a container that may not have
// started yet, following symlinks, with its tar header and the path it
// resolved to. A missing path returns an error that cerrdefs.IsNotFound accepts.
func ReadContainerFile(nameOrID string, containerPath string) ([]byte, *tar.Header, string, error) {
	ctx, apiClient, err := GetDockerClient()
	if err != nil {
		return nil, nil, "", err
	}
	p := containerPath
	for range 10 {
		res, err := apiClient.CopyFromContainer(ctx, nameOrID, client.CopyFromContainerOptions{SourcePath: p})
		if err != nil {
			return nil, nil, "", err
		}
		if res.Stat.Mode&os.ModeSymlink != 0 && res.Stat.LinkTarget != "" {
			_ = res.Content.Close()
			target := res.Stat.LinkTarget
			if !path.IsAbs(target) { //nolint:forbidigo // container path
				target = path.Join(path.Dir(p), target) //nolint:forbidigo // container path
			}
			p = target
			continue
		}
		defer res.Content.Close()
		tr := tar.NewReader(res.Content)
		hdr, err := tr.Next()
		if err != nil {
			return nil, nil, "", err
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil, nil, "", fmt.Errorf("%s is not a regular file", p)
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			return nil, nil, "", err
		}
		return content, hdr, p, nil
	}
	return nil, nil, "", fmt.Errorf("too many levels of symbolic links at %s", containerPath)
}
