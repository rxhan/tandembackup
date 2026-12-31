// Package herkunft prüft, ob ein Agent-Paket wirklich aus dem Release-Ablauf
// dieses Projekts stammt. Grundlage ist der Herkunftsnachweis, den GitHub beim
// Bauen erzeugt: ein kurzlebiges Zertifikat von Sigstore, das Repository, Ablauf
// und Tag nennt, dazu ein Eintrag im öffentlichen Transparenzprotokoll. Es gibt
// keinen Signaturschlüssel, der gestohlen werden könnte.
package herkunft

import (
	_ "embed" // trusted_root.json
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"golang.org/x/mod/semver"
)

const (
	projekt = "https://github.com/rxhan/tandembackup"
	ablauf  = projekt + "/.github/workflows/release.yml@refs/tags/v"
	issuer  = "https://token.actions.githubusercontent.com"
	slsa    = "https://slsa.dev/provenance/v1"
)

// Die öffentlichen Schlüssel von Sigstore. Jeder Agent bringt den Stand seines
// Releases mit. Erneuern: go run ./internal/herkunft/wurzel
//
//go:embed trusted_root.json
var wurzel []byte

// Pruefen prüft den Nachweis für die SHA-256-Summe einer Datei und liefert die
// Version aus dem Zertifikat. passt entscheidet anhand von Name und Version, ob
// es die erwartete Datei ist.
func Pruefen(nachweis, sha256 []byte, passt func(name, version string) bool) (string, error) {
	r, err := root.NewTrustedRootFromJSON(wurzel)
	if err != nil {
		return "", err
	}
	return pruefen(r, nachweis, sha256, passt)
}

func pruefen(r root.TrustedMaterial, nachweis, sha256 []byte, passt func(name, version string) bool) (string, error) {
	var b bundle.Bundle
	if err := b.UnmarshalJSON(nachweis); err != nil {
		return "", fmt.Errorf("Herkunftsnachweis unlesbar: %w", err)
	}
	return pruefeEntitaet(r, &b, sha256, passt, verify.WithSignedCertificateTimestamps(1))
}

func pruefeEntitaet(r root.TrustedMaterial, b verify.SignedEntity, sha256 []byte, passt func(name, version string) bool, zusatz ...verify.VerifierOption) (string, error) {
	v, err := verify.NewVerifier(r, append(zusatz, verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))...)
	if err != nil {
		return "", err
	}
	id, err := verify.NewShortCertificateIdentity(issuer, "", "", "^"+strings.NewReplacer(".", `\.`).Replace(ablauf)+`[0-9][0-9A-Za-z.-]*$`)
	if err != nil {
		return "", err
	}
	e, err := v.Verify(b, verify.NewPolicy(verify.WithArtifactDigest("sha256", sha256), verify.WithCertificateIdentity(id)))
	if err != nil {
		return "", fmt.Errorf("Herkunftsnachweis ungültig: %w", err)
	}
	if e.Signature == nil || e.Signature.Certificate == nil || e.Statement == nil {
		return "", errors.New("Herkunftsnachweis unvollständig")
	}
	c := e.Signature.Certificate
	tag, ok := strings.CutPrefix(c.SourceRepositoryRef, "refs/tags/")
	if !ok || !semver.IsValid(tag) || c.SubjectAlternativeName != strings.TrimSuffix(ablauf, "v")+tag ||
		c.SourceRepositoryURI != projekt || c.RunnerEnvironment != "github-hosted" || e.Statement.GetPredicateType() != slsa {
		return "", errors.New("Das Paket stammt nicht aus einem Release von TandemBackup")
	}
	version := strings.TrimPrefix(tag, "v")
	for _, s := range e.Statement.GetSubject() {
		if s.GetDigest()["sha256"] == hex.EncodeToString(sha256) && passt(s.GetName(), version) {
			return version, nil
		}
	}
	return "", errors.New("Das Paket ist nicht für dieses Gerät bestimmt")
}

// Neuer meldet, ob a eine höhere Version als b ist. Unbekannte Versionen gelten als älteste.
func Neuer(a, b string) bool { return semver.Compare("v"+a, "v"+b) > 0 }

// Gueltig meldet, ob s eine Versionsnummer ist.
func Gueltig(s string) bool { return semver.IsValid("v" + s) }
