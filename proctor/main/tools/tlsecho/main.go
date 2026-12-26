package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const (
	toolFailed    = 125
	echoALPN      = "zest-echo"
	httpALPN      = "http/1.1"
	serverName    = "tlsecho.test"
	echoPrefix    = "echo:"
	certLife      = 24 * time.Hour
	serialBits    = 128
	caFileName    = "ca.pem"
	portFileName  = "port"
	expiredFlag   = "--expired"
	untrustedFlag = "--untrusted"
	expiredEnd    = -time.Minute
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	leafEnd, protocol, expiredExtra := certLife, echoALPN, false
	if len(args) > 0 {
		switch args[0] {
		case expiredFlag:
			leafEnd, protocol, args = expiredEnd, httpALPN, args[1:]
		case untrustedFlag:
			protocol, expiredExtra, args = httpALPN, true, args[1:]
		}
	}
	if len(args) < 3 || args[0] == "" || args[1] != "--" {
		return fail(errors.New("usage: zest-tls-echo [--expired | --untrusted] FOLDER -- PROGRAM [ARGUMENTS...]"))
	}
	folder, program := args[0], args[2:]
	caPEM, leaf, err := certificates(leafEnd)
	if err != nil {
		return fail(err)
	}
	if expiredExtra {
		_, extra, err := certificates(expiredEnd)
		if err != nil {
			return fail(err)
		}
		leaf.Certificate = append(leaf.Certificate, extra.Certificate...)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS12, NextProtos: []string{protocol}})
	if err != nil {
		return fail(fmt.Errorf("listening: %w", err))
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fail(errors.Join(fmt.Errorf("the listener's address %s isn't tcp", ln.Addr()), ln.Close()))
	}
	if err := writeFiles(folder, caPEM, addr.Port); err != nil {
		return fail(errors.Join(err, ln.Close()))
	}
	served := make(chan error, 1)
	go func() { served <- serve(ln) }()
	cmd := exec.Command(program[0], program[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	code, runErr := exitCode(cmd.Run())
	closeErr := ln.Close()
	if serveErr := <-served; serveErr != nil {
		return fail(fmt.Errorf("serving: %w", serveErr))
	}
	if runErr != nil {
		return fail(fmt.Errorf("running %s: %w", program[0], runErr))
	}
	if closeErr != nil {
		return fail(fmt.Errorf("closing the listener: %w", closeErr))
	}
	return code
}

func fail(err error) int {
	fmt.Fprintf(os.Stderr, "zest-tls-echo: %v\n", err)
	return toolFailed
}

func exitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 0, err
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal()), nil
	}
	return exit.ExitCode(), nil
}

func certificates(leafEnd time.Duration) ([]byte, tls.Certificate, error) {
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("making the CA key: %w", err)
	}
	caSerial, err := serial()
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	ca := &x509.Certificate{
		SerialNumber:          caSerial,
		Subject:               pkix.Name{CommonName: "zest-tls-echo CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(certLife),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("signing the CA: %w", err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("making the server key: %w", err)
	}
	leafSerial, err := serial()
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	leaf := &x509.Certificate{
		SerialNumber: leafSerial,
		Subject:      pkix.Name{CommonName: serverName},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(leafEnd),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{serverName},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, fmt.Errorf("signing the server certificate: %w", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	return caPEM, tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}, nil
}

func serial() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBits))
	if err != nil {
		return nil, fmt.Errorf("making a serial number: %w", err)
	}
	return n, nil
}

func writeFiles(folder string, caPEM []byte, port int) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return fmt.Errorf("making %s: %w", folder, err)
	}
	if err := os.WriteFile(filepath.Join(folder, caFileName), caPEM, 0o600); err != nil {
		return fmt.Errorf("writing the CA: %w", err)
	}
	if err := os.WriteFile(filepath.Join(folder, portFileName), []byte(strconv.Itoa(port)), 0o600); err != nil {
		return fmt.Errorf("writing the port: %w", err)
	}
	return nil
}

func serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		go echo(conn)
	}
}

func echo(conn net.Conn) {
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			if _, werr := io.WriteString(conn, echoPrefix+line); werr != nil {
				err = werr
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				fmt.Fprintf(os.Stderr, "zest-tls-echo: connection from %s: %v\n", conn.RemoteAddr(), err)
			}
			if cerr := conn.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) {
				fmt.Fprintf(os.Stderr, "zest-tls-echo: closing the connection from %s: %v\n", conn.RemoteAddr(), cerr)
			}
			return
		}
	}
}
