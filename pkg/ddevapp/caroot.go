package ddevapp

import (
	"archive/tar"
	"bytes"
	"cmp"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	composeTypes "github.com/compose-spec/compose-go/v2/types"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/util"
	"github.com/moby/moby/api/types/container"
)

// CAROOTContainerDir is CAROOT in the ddev-webserver image, where web holds
// its own copy of the host's mkcert root CA.
const CAROOTContainerDir = "/usr/local/lib/ddev/mkcert"

// CAContainerPath is the mkcert root CA in every container, for trust stores
// that DDEV doesn't fill.
const CAContainerPath = CAROOTContainerDir + "/rootCA.pem"

const localCAAnchorDir = "/usr/local/share/ca-certificates"

// caBundles maps each system CA bundle to the directory it is rebuilt from,
// where a copy of the CA keeps it in the bundle after a rebuild.
var caBundles = map[string]string{
	"/etc/ssl/certs/ca-certificates.crt":                localCAAnchorDir,                   // Debian, Alpine, Arch
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem": "/etc/pki/ca-trust/source/anchors", // Fedora, RHEL
	"/etc/ssl/ca-bundle.pem":                            "/etc/pki/trust/anchors",           // openSUSE
}

// caBundleEnvVars name bundles that images use instead of the system one,
// such as curlimages/curl with CURL_CA_BUNDLE.
var caBundleEnvVars = []string{"CURL_CA_BUNDLE", "SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "GIT_SSL_CAINFO"}

const (
	caBlockBegin  = "# BEGIN DDEV mkcert root CA\n"
	caBlockEnd    = "# END DDEV mkcert root CA\n"
	nodeCAEnvName = "NODE_EXTRA_CA_CERTS"
)

// trustsDdevCertificates reports whether DDEV adds its CA to the service's
// trust stores, which x-ddev.omit-ddev-certificates turns off.
func trustsDdevCertificates(service composeTypes.ServiceConfig) bool {
	var x XDdevExtension
	// The error is ignored because omit-ddev-certificates still decodes when another field doesn't
	found, _ := service.Extensions.Get("x-ddev", &x)
	return !service.ReadOnly && !(found && x.OmitDdevCertificates)
}

// withDdevCA returns bundle with ca appended between DDEV's markers, replacing
// an earlier block, and whether that changed the bundle.
func withDdevCA(bundle []byte, ca []byte) ([]byte, bool) {
	block := caBlockBegin + strings.TrimRight(string(ca), "\r\n") + "\n" + caBlockEnd
	s := string(bundle)
	if i := strings.Index(s, caBlockBegin); i >= 0 {
		if j := strings.Index(s[i:], caBlockEnd); j >= 0 {
			end := i + j + len(caBlockEnd)
			if s[i:end] == block {
				return bundle, false
			}
			s = s[:i] + s[end:]
		}
	}
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return []byte(s + block), true
}

// trustCAInServices adds the host's mkcert root CA to the containers of the
// project's services, or of only those named, before they start. web always
// gets it, with the key to sign its own certificate.
func trustCAInServices(project *composeTypes.Project, only []string) {
	defer util.TimeTrackC("trustCAInServices")()
	caRoot := hostCAROOT()
	if caRoot == "" {
		return
	}
	ca, caErr := os.ReadFile(filepath.Join(caRoot, "rootCA.pem"))
	key, keyErr := os.ReadFile(filepath.Join(caRoot, "rootCA-key.pem"))
	if err := cmp.Or(caErr, keyErr); err != nil {
		util.Warning("Unable to read the mkcert root CA: %v", err)
		return
	}
	ca = bytes.ReplaceAll(ca, []byte("\r\n"), []byte("\n"))

	var wg sync.WaitGroup
	for name, service := range project.Services {
		if (len(only) > 0 && !slices.Contains(only, name)) || (name != "web" && !trustsDdevCertificates(service)) {
			continue
		}
		containers, _ := dockerutil.FindContainersByLabels(map[string]string{
			"com.docker.compose.project": project.Name,
			"com.docker.compose.service": name,
		})
		for _, c := range containers {
			wg.Go(func() {
				var webKey []byte
				if name == "web" {
					webKey = key
				}
				if err := addCAToContainer(strings.TrimPrefix(c.Names[0], "/"), ca, webKey); err != nil {
					util.Warning("Unable to add the mkcert root CA to service %s, set x-ddev.omit-ddev-certificates: true to skip it: %v", name, err)
				}
			})
		}
	}
	wg.Wait()
}

// addCAToContainer writes ca, and key when given, to CAROOTContainerDir, and
// adds ca to the container's bundles and the directories they are rebuilt from.
// Paths on mounts are left alone: writing there would change a volume or host files.
func addCAToContainer(name string, ca []byte, key []byte) error {
	c, err := dockerutil.InspectContainer(name)
	if err == nil && c.Config == nil {
		err = fmt.Errorf("no container named %s", name)
	}
	if err != nil {
		return err
	}
	onMount := func(p string) bool {
		return slices.ContainsFunc(c.Mounts, func(m container.MountPoint) bool {
			return p == m.Destination || strings.HasPrefix(p, strings.TrimSuffix(m.Destination, "/")+"/")
		})
	}
	bundles := maps.Clone(caBundles)
	for _, kv := range c.Config.Env {
		if k, v, _ := strings.Cut(kv, "="); slices.Contains(caBundleEnvVars, k) && strings.HasPrefix(v, "/") {
			if _, ok := bundles[v]; !ok {
				bundles[v] = ""
			}
		}
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(p string, mode int64, uid int, gid int, content []byte) error {
		if onMount(p) {
			return nil
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: strings.TrimPrefix(p, "/"), Mode: mode, Uid: uid, Gid: gid, Size: int64(len(content)), ModTime: time.Now()}); err != nil {
			return err
		}
		_, err := tw.Write(content)
		return err
	}
	// web's start.sh runs mkcert as the container user, which must own the key.
	uid, gid := 0, 0
	if key != nil {
		uidStr, gidStr, _ := dockerutil.GetContainerUser()
		uid, _ = strconv.Atoi(uidStr)
		gid, _ = strconv.Atoi(gidStr)
		if err = add(CAROOTContainerDir+"/rootCA-key.pem", 0600, uid, gid, key); err != nil {
			return err
		}
	}
	if err = add(CAContainerPath, 0644, uid, gid, ca); err != nil {
		return err
	}
	for bundle, anchorDir := range bundles {
		content, hdr, resolved, err := dockerutil.ReadContainerFile(name, bundle)
		if cerrdefs.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		if updated, changed := withDdevCA(content, ca); changed {
			if err = add(resolved, hdr.Mode, hdr.Uid, hdr.Gid, updated); err != nil {
				return err
			}
		}
		if anchorDir != "" {
			if err = add(anchorDir+"/"+caAnchorName(anchorDir, ca, key != nil), 0644, 0, 0, ca); err != nil {
				return err
			}
		}
	}
	if err = tw.Close(); err != nil {
		return err
	}
	return dockerutil.CopyArchiveToContainer(name, "/", &buf)
}

func caAnchorName(dir string, ca []byte, web bool) string {
	// Keep the mkcert filename that web entrypoint hooks expect even when
	// mkcert -install skips writing it because the system already trusts the CA.
	if web && dir == localCAAnchorDir {
		if block, _ := pem.Decode(ca); block != nil {
			if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
				return "mkcert_development_CA_" + cert.SerialNumber.String() + ".crt"
			}
		}
	}
	return "ddev-mkcert-rootCA.crt"
}

// hostCAROOT returns the host's mkcert CAROOT when it holds a root CA and key.
func hostCAROOT() string {
	caRoot := globalconfig.GetCAROOT()
	if caRoot == "" || !fileutil.FileIsReadable(filepath.Join(caRoot, "rootCA.pem")) || !fileutil.FileIsReadable(filepath.Join(caRoot, "rootCA-key.pem")) {
		return ""
	}
	return caRoot
}
