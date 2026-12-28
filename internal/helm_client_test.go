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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
	helmAction "helm.sh/helm/v4/pkg/action"
	helmKube "helm.sh/helm/v4/pkg/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	addonsv1alpha1 "sigs.k8s.io/cluster-api-addon-provider-helm/api/v1alpha1"
)

func TestNewDefaultRegistryClient(t *testing.T) {
	t.Parallel()

	emptyFilepath := filepath.Join(t.TempDir(), "empty-file")
	NewWithT(t).Expect(os.Create(emptyFilepath)).Error().ShouldNot(HaveOccurred())
	certFilePath, keyFilePath := writeTestClientCertificate(t)

	testCases := []struct {
		name                  string
		credentialsPath       string
		enableCache           bool
		caFilePath            string
		certFilePath          string
		keyFilePath           string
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
		{
			name:                  "valid client certificate",
			credentialsPath:       "",
			enableCache:           true,
			caFilePath:            "testdata/ca-bundle.pem",
			certFilePath:          certFilePath,
			keyFilePath:           keyFilePath,
			insecureSkipTLSVerify: false,
			assertErr:             Not(HaveOccurred()),
			assertClient:          Not(BeNil()),
		},
		{
			name:                  "invalid client certificate path",
			credentialsPath:       "",
			enableCache:           true,
			certFilePath:          filepath.Join(t.TempDir(), "non-existing"),
			keyFilePath:           keyFilePath,
			insecureSkipTLSVerify: false,
			assertErr:             MatchError(ContainSubstring("can't load client certificate and key")),
			assertClient:          BeNil(),
		},
		{
			name:                  "client certificate without key",
			credentialsPath:       "",
			enableCache:           true,
			certFilePath:          certFilePath,
			insecureSkipTLSVerify: false,
			assertErr:             MatchError(ContainSubstring("can't load client certificate and key")),
			assertClient:          BeNil(),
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
				tc.certFilePath,
				tc.keyFilePath,
				tc.insecureSkipTLSVerify,
			)
			g.Expect(err).To(tc.assertErr)
			g.Expect(client).To(tc.assertClient)
		})
	}
}

func TestNewClientTLSWithClientCertificate(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	certFilePath, keyFilePath := writeTestClientCertificate(t)

	config, err := newClientTLS("", certFilePath, keyFilePath, false)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(config.Certificates).To(HaveLen(1))
	g.Expect(config.RootCAs).To(BeNil())
	g.Expect(config.InsecureSkipVerify).To(BeFalse())

	config, err = newClientTLS("", "", "", false)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(config.Certificates).To(BeEmpty())
}

// writeTestClientCertificate writes a self-signed client certificate and key to temporary files and returns their paths.
func writeTestClientCertificate(t *testing.T) (string, string) {
	t.Helper()
	g := NewWithT(t)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	g.Expect(err).NotTo(HaveOccurred())

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	g.Expect(err).NotTo(HaveOccurred())

	keyDER, err := x509.MarshalECPrivateKey(key)
	g.Expect(err).NotTo(HaveOccurred())

	dir := t.TempDir()
	certFilePath := filepath.Join(dir, "tls.crt")
	keyFilePath := filepath.Join(dir, "tls.key")
	g.Expect(os.WriteFile(certFilePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)).To(Succeed())
	g.Expect(os.WriteFile(keyFilePath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600)).To(Succeed())

	return certFilePath, keyFilePath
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
