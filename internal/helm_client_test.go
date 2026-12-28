/*
Copyright 2025 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
	helmAction "helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/common"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	helmLoader "helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/chart/v2/util"
	helmCli "helm.sh/helm/v4/pkg/cli"
	helmKube "helm.sh/helm/v4/pkg/kube"
	"helm.sh/helm/v4/pkg/registry"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	addonsv1alpha1 "sigs.k8s.io/cluster-api-addon-provider-helm/api/v1alpha1"
)

func TestNewDefaultRegistryClient(t *testing.T) {
	t.Parallel()

	emptyFilepath := filepath.Join(t.TempDir(), "empty-file")
	NewWithT(t).Expect(os.Create(emptyFilepath)).Error().ShouldNot(HaveOccurred())

	testCases := []struct {
		name                  string
		credentialsPath       string
		enableCache           bool
		caFilePath            string
		insecureSkipTLSVerify bool
		assertErr             types.GomegaMatcher
		assertClient          types.GomegaMatcher
	}{
		{
			name:                  "default config",
			credentialsPath:       "",
			enableCache:           true,
			caFilePath:            "",
			insecureSkipTLSVerify: false,
			assertErr:             Not(HaveOccurred()),
			assertClient:          Not(BeNil()),
		},
		{
			name:                  "skip tls verification",
			credentialsPath:       "",
			enableCache:           true,
			caFilePath:            "",
			insecureSkipTLSVerify: true,
			assertErr:             Not(HaveOccurred()),
			assertClient:          Not(BeNil()),
		},
		{
			name:                  "invalid ca bundle path",
			credentialsPath:       "",
			enableCache:           true,
			caFilePath:            filepath.Join(t.TempDir(), "non-existing"),
			insecureSkipTLSVerify: false,
			assertErr:             MatchError(ContainSubstring("can't create TLS config")),
			assertClient:          BeNil(),
		},
		{
			name:                  "empty ca bundle file",
			credentialsPath:       "",
			enableCache:           true,
			caFilePath:            emptyFilepath,
			insecureSkipTLSVerify: false,
			assertErr:             MatchError(ContainSubstring("failed to append certificates from file")),
			assertClient:          BeNil(),
		},
		{
			name:                  "valid ca bundle",
			credentialsPath:       "",
			enableCache:           true,
			caFilePath:            "testdata/ca-bundle.pem",
			insecureSkipTLSVerify: false,
			assertErr:             Not(HaveOccurred()),
			assertClient:          Not(BeNil()),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			client, err := newDefaultRegistryClient(
				tc.credentialsPath,
				tc.enableCache,
				tc.caFilePath,
				tc.insecureSkipTLSVerify,
			)
			g.Expect(err).To(tc.assertErr)
			g.Expect(client).To(tc.assertClient)
		})
	}
}

func TestGenerateHelmInstallConfig(t *testing.T) {
	t.Parallel()

	timeout := &metav1.Duration{Duration: 5 * time.Minute}

	testCases := []struct {
		name        string
		helmOptions *addonsv1alpha1.HelmOptions
		assert      func(*GomegaWithT, *helmAction.Install)
	}{
		{
			name:        "nil helmOptions returns defaults",
			helmOptions: nil,
			assert: func(g *GomegaWithT, install *helmAction.Install) {
				g.Expect(install.CreateNamespace).To(BeTrue())
				g.Expect(install.TakeOwnership).To(BeFalse())
				g.Expect(install.DisableHooks).To(BeFalse())
				g.Expect(install.WaitStrategy).To(Equal(helmKube.HookOnlyStrategy))
			},
		},
		{
			name:        "empty helmOptions",
			helmOptions: &addonsv1alpha1.HelmOptions{},
			assert: func(g *GomegaWithT, install *helmAction.Install) {
				g.Expect(install.TakeOwnership).To(BeFalse())
				g.Expect(install.CreateNamespace).To(BeFalse())
				g.Expect(install.DisableHooks).To(BeFalse())
			},
		},
		{
			name: "TakeOwnership set to true",
			helmOptions: &addonsv1alpha1.HelmOptions{
				TakeOwnership: true,
			},
			assert: func(g *GomegaWithT, install *helmAction.Install) {
				g.Expect(install.TakeOwnership).To(BeTrue())
			},
		},
		{
			name: "Wait set to false",
			helmOptions: &addonsv1alpha1.HelmOptions{
				Wait: false,
			},
			assert: func(g *GomegaWithT, install *helmAction.Install) {
				g.Expect(install.WaitStrategy).To(Equal(helmKube.HookOnlyStrategy))
			},
		},
		{
			name: "all options set",
			helmOptions: &addonsv1alpha1.HelmOptions{
				DisableHooks:             true,
				Wait:                     true,
				WaitForJobs:              true,
				Timeout:                  timeout,
				SkipCRDs:                 true,
				SubNotes:                 true,
				DisableOpenAPIValidation: true,
				Atomic:                   true,
				TakeOwnership:            true,
				Install: addonsv1alpha1.HelmInstallOptions{
					CreateNamespace: true,
					IncludeCRDs:     true,
				},
			},
			assert: func(g *GomegaWithT, install *helmAction.Install) {
				g.Expect(install.DisableHooks).To(BeTrue())
				g.Expect(install.WaitStrategy).To(Equal(helmKube.StatusWatcherStrategy))
				g.Expect(install.WaitForJobs).To(BeTrue())
				g.Expect(install.Timeout).To(Equal(5 * time.Minute))
				g.Expect(install.SkipCRDs).To(BeTrue())
				g.Expect(install.SubNotes).To(BeTrue())
				g.Expect(install.DisableOpenAPIValidation).To(BeTrue())
				g.Expect(install.RollbackOnFailure).To(BeTrue())
				g.Expect(install.TakeOwnership).To(BeTrue())
				g.Expect(install.CreateNamespace).To(BeTrue())
				g.Expect(install.IncludeCRDs).To(BeTrue())
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			actionConfig := &helmAction.Configuration{}
			install := generateHelmInstallConfig(actionConfig, tc.helmOptions)
			g.Expect(install).ToNot(BeNil())
			tc.assert(g, install)
		})
	}
}

func TestGenerateHelmUpgradeConfig(t *testing.T) {
	t.Parallel()

	timeout := &metav1.Duration{Duration: 5 * time.Minute}

	testCases := []struct {
		name        string
		helmOptions *addonsv1alpha1.HelmOptions
		assert      func(*GomegaWithT, *helmAction.Upgrade)
	}{
		{
			name:        "nil helmOptions returns defaults",
			helmOptions: nil,
			assert: func(g *GomegaWithT, upgrade *helmAction.Upgrade) {
				g.Expect(upgrade.TakeOwnership).To(BeFalse())
				g.Expect(upgrade.DisableHooks).To(BeFalse())
				g.Expect(upgrade.WaitStrategy).To(Equal(helmKube.HookOnlyStrategy))
			},
		},
		{
			name:        "empty helmOptions",
			helmOptions: &addonsv1alpha1.HelmOptions{},
			assert: func(g *GomegaWithT, upgrade *helmAction.Upgrade) {
				g.Expect(upgrade.TakeOwnership).To(BeFalse())
				g.Expect(upgrade.DisableHooks).To(BeFalse())
			},
		},
		{
			name: "TakeOwnership set to true",
			helmOptions: &addonsv1alpha1.HelmOptions{
				TakeOwnership: true,
			},
			assert: func(g *GomegaWithT, upgrade *helmAction.Upgrade) {
				g.Expect(upgrade.TakeOwnership).To(BeTrue())
			},
		},
		{
			name: "Wait set to false",
			helmOptions: &addonsv1alpha1.HelmOptions{
				Wait: false,
			},
			assert: func(g *GomegaWithT, upgrade *helmAction.Upgrade) {
				g.Expect(upgrade.WaitStrategy).To(Equal(helmKube.HookOnlyStrategy))
			},
		},
		{
			name: "all options set",
			helmOptions: &addonsv1alpha1.HelmOptions{
				DisableHooks:             true,
				Wait:                     true,
				WaitForJobs:              true,
				Timeout:                  timeout,
				SkipCRDs:                 true,
				SubNotes:                 true,
				DisableOpenAPIValidation: true,
				Atomic:                   true,
				TakeOwnership:            true,
				Upgrade: addonsv1alpha1.HelmUpgradeOptions{
					Force:                true,
					ResetValues:          true,
					ReuseValues:          true,
					ResetThenReuseValues: true,
					MaxHistory:           10,
					CleanupOnFail:        true,
				},
			},
			assert: func(g *GomegaWithT, upgrade *helmAction.Upgrade) {
				g.Expect(upgrade.DisableHooks).To(BeTrue())
				g.Expect(upgrade.WaitStrategy).To(Equal(helmKube.StatusWatcherStrategy))
				g.Expect(upgrade.WaitForJobs).To(BeTrue())
				g.Expect(upgrade.Timeout).To(Equal(5 * time.Minute))
				g.Expect(upgrade.SkipCRDs).To(BeTrue())
				g.Expect(upgrade.SubNotes).To(BeTrue())
				g.Expect(upgrade.DisableOpenAPIValidation).To(BeTrue())
				g.Expect(upgrade.RollbackOnFailure).To(BeTrue())
				g.Expect(upgrade.TakeOwnership).To(BeTrue())
				g.Expect(upgrade.ForceReplace).To(BeTrue())
				g.Expect(upgrade.ResetValues).To(BeTrue())
				g.Expect(upgrade.ReuseValues).To(BeTrue())
				g.Expect(upgrade.ResetThenReuseValues).To(BeTrue())
				g.Expect(upgrade.MaxHistory).To(Equal(10))
				g.Expect(upgrade.CleanupOnFail).To(BeTrue())
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			actionConfig := &helmAction.Configuration{}
			upgrade := generateHelmUpgradeConfig(actionConfig, tc.helmOptions)
			g.Expect(upgrade).ToNot(BeNil())
			tc.assert(g, upgrade)
		})
	}
}

func TestChartReference(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		repoURL string
		digest  string
		want    string
	}{
		{name: "HTTP repository", repoURL: "https://charts.example.com", want: "nginx"},
		{name: "HTTP repository with digest", repoURL: "https://charts.example.com", digest: "sha256:abc", want: "nginx"},
		{name: "OCI repository", repoURL: "oci://registry.example.com/charts", want: "oci://registry.example.com/charts/nginx"},
		{name: "OCI repository with digest", repoURL: "oci://registry.example.com/charts", digest: "sha256:abc", want: "oci://registry.example.com/charts/nginx@sha256:abc"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			chartName, _, err := getHelmChartAndRepoName("nginx", tc.repoURL)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(chartReference(chartName, tc.repoURL, tc.digest)).To(Equal(tc.want))
		})
	}
}

func TestLocateVersion(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		repoURL string
		digest  string
		want    string
	}{
		{name: "HTTP repository", repoURL: "https://charts.example.com", digest: "sha256:abc", want: "1.2.3"},
		{name: "OCI repository", repoURL: "oci://registry.example.com/charts", want: "1.2.3"},
		{name: "OCI repository with digest", repoURL: "oci://registry.example.com/charts", digest: "sha256:abc"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			NewWithT(t).Expect(locateVersion(tc.repoURL, "1.2.3", tc.digest)).To(Equal(tc.want))
		})
	}
}

// savedChart writes a chart named nginx at the version to a new archive and returns its path.
func savedChart(t *testing.T, version, values string) string {
	t.Helper()
	path, err := util.Save(&chart.Chart{
		Metadata: &chart.Metadata{APIVersion: chart.APIVersionV2, Name: "nginx", Version: version},
		Raw:      []*common.File{{Name: "values.yaml", Data: []byte(values)}},
	}, t.TempDir())
	NewWithT(t).Expect(err).NotTo(HaveOccurred())

	return path
}

func TestVerifyChart(t *testing.T) {
	t.Parallel()

	chartPath := savedChart(t, "1.2.3", "")
	c, err := helmLoader.Load(chartPath)
	NewWithT(t).Expect(err).NotTo(HaveOccurred())
	archive, err := os.ReadFile(chartPath)
	NewWithT(t).Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(archive)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	const httpRepo, ociRepo = "https://charts.example.com", "oci://registry.example.com/charts"

	testCases := []struct {
		name    string
		repoURL string
		version string
		digest  string
		wantErr bool
	}{
		{name: "no digest", repoURL: httpRepo, version: "1.2.3"},
		{name: "matching digest", repoURL: httpRepo, version: "1.2.3", digest: digest},
		{name: "other digest", repoURL: httpRepo, version: "1.2.3", digest: "sha256:abc", wantErr: true},
		{name: "OCI chart of the version", repoURL: ociRepo, version: "1.2.3", digest: "sha256:abc"},
		{name: "OCI chart of the version with a v prefix", repoURL: ociRepo, version: "v1.2.3", digest: "sha256:abc"},
		{name: "OCI chart of another version", repoURL: ociRepo, version: "1.2.4", digest: "sha256:abc", wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)
			err := verifyChart(chartPath, c, tc.repoURL, tc.version, tc.digest)
			if tc.wantErr {
				g.Expect(err).To(HaveOccurred())
			} else {
				g.Expect(err).NotTo(HaveOccurred())
			}
		})
	}
}

// ociRegistry serves charts as an OCI registry does, by digest and by tag, and returns each chart's manifest digest.
// Each chart is tagged with its version, so a later chart of the same version moves the tag from an earlier one.
func ociRegistry(t *testing.T, charts ...string) (*httptest.Server, []string) {
	t.Helper()
	g := NewWithT(t)
	blobs := map[string][]byte{}
	manifests := map[string][]byte{}
	digestOf := func(data []byte) string {
		sum := sha256.Sum256(data)

		return "sha256:" + hex.EncodeToString(sum[:])
	}
	blob := func(mediaType string, data []byte) map[string]any {
		blobs[digestOf(data)] = data

		return map[string]any{"mediaType": mediaType, "digest": digestOf(data), "size": len(data)}
	}
	digests := make([]string, 0, len(charts))
	for _, chartPath := range charts {
		c, err := helmLoader.Load(chartPath)
		g.Expect(err).NotTo(HaveOccurred())
		archive, err := os.ReadFile(chartPath)
		g.Expect(err).NotTo(HaveOccurred())
		config, err := json.Marshal(c.Metadata)
		g.Expect(err).NotTo(HaveOccurred())
		manifest, err := json.Marshal(map[string]any{
			"schemaVersion": 2,
			"mediaType":     "application/vnd.oci.image.manifest.v1+json",
			"config":        blob(registry.ConfigMediaType, config),
			"layers":        []any{blob(registry.ChartLayerMediaType, archive)},
		})
		g.Expect(err).NotTo(HaveOccurred())
		manifests[digestOf(manifest)] = manifest
		manifests[c.Metadata.Version] = manifest
		digests = append(digests, digestOf(manifest))
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data []byte
		contentType := "application/octet-stream"
		if ref, ok := strings.CutPrefix(r.URL.Path, "/v2/charts/nginx/manifests/"); ok {
			data, contentType = manifests[ref], "application/vnd.oci.image.manifest.v1+json"
		} else if digest, ok := strings.CutPrefix(r.URL.Path, "/v2/charts/nginx/blobs/"); ok {
			data = blobs[digest]
		}
		if data == nil {
			http.NotFound(w, r)

			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Docker-Content-Digest", digestOf(data))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	}))
	t.Cleanup(server.Close)

	return server, digests
}

func TestLocatePinnedOCIChartAfterItsTagMoved(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	server, digests := ociRegistry(t, savedChart(t, "1.2.3", "pinned: true\n"), savedChart(t, "1.2.3", "pinned: false\n"))
	registryClient, err := registry.NewClient(registry.ClientOptPlainHTTP())
	g.Expect(err).NotTo(HaveOccurred())
	settings := helmCli.New()
	settings.RepositoryCache = t.TempDir()
	settings.RepositoryConfig = filepath.Join(t.TempDir(), "repositories.yaml")
	repoURL := "oci://" + strings.TrimPrefix(server.URL, "http://") + "/charts"

	version, digest, err := addonsv1alpha1.SplitChartDigest("1.2.3@" + digests[0])
	g.Expect(err).NotTo(HaveOccurred())
	chartName, _, err := getHelmChartAndRepoName("nginx", repoURL)
	g.Expect(err).NotTo(HaveOccurred())
	reference := chartReference(chartName, repoURL, digest)
	install := helmAction.NewInstall(&helmAction.Configuration{RegistryClient: registryClient})

	install.Version = version
	_, err = install.LocateChart(reference, settings)
	g.Expect(err).To(HaveOccurred())

	install.Version = locateVersion(repoURL, version, digest)
	chartPath, err := install.LocateChart(reference, settings)
	g.Expect(err).NotTo(HaveOccurred())
	c, err := helmLoader.Load(chartPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(verifyChart(chartPath, c, repoURL, version, digest)).To(Succeed())
	g.Expect(c.Values).To(HaveKeyWithValue("pinned", true))
}
