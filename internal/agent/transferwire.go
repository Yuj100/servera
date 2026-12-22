package agent

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// What a volume's transfer and an image's copy have in common: one connection, opened by a line with a
// token, and a verdict on what arrived.

// acceptOne waits at listen for the sender that knows the token, hands what it sends to handle and
// answers with the result. The sender's first line is magic and fields words, the token first.
func acceptOne(listen, magic, token string, fields int, handle func(br *bufio.Reader, hello []string) (*transferResult, error)) error {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	defer ln.Close()
	if tl, ok := ln.(*net.TCPListener); ok {
		_ = tl.SetDeadline(time.Now().Add(10 * time.Minute))
	}
	for {
		conn, err := ln.Accept()
		if err != nil {
			return fmt.Errorf("no sender connected: %w", err)
		}
		br := bufio.NewReaderSize(conn, 1<<20)
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		line, err := br.ReadString('\n')
		rest, known := strings.CutPrefix(line, magic)
		hello := strings.Fields(rest)
		if err != nil || !known || len(hello) != fields || subtle.ConstantTimeCompare([]byte(hello[0]), []byte(token)) != 1 {
			fmt.Fprint(conn, "ERR unauthorized\n")
			conn.Close()
			continue // ignore strangers, keep waiting for the real sender
		}
		_ = conn.SetReadDeadline(time.Time{})
		res, err := handle(br, hello)
		if err != nil {
			fmt.Fprintf(conn, "ERR %s\n", err)
			conn.Close()
			return err
		}
		fmt.Fprintf(conn, "OK %s %d\n", res.SHA256, res.Bytes)
		conn.Close()
		return printResult(*res)
	}
}

// dialReceiver connects to the receiver, which may still be starting.
func dialReceiver(ctx context.Context, to string) (net.Conn, error) {
	var conn net.Conn
	var err error
	for range 60 {
		if conn, err = (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", to); err == nil {
			return conn, nil
		}
		time.Sleep(time.Second)
	}
	return nil, fmt.Errorf("connect to receiver: %w", err)
}

// finishSend ends what went through cw with its checksum and waits for the receiver's verdict.
func finishSend(conn net.Conn, bw *bufio.Writer, cw *countingHashWriter) error {
	sum := hex.EncodeToString(cw.h.Sum(nil))
	fmt.Fprintf(bw, "\nSHA256 %s %d\n", sum, cw.n)
	if err := bw.Flush(); err != nil {
		return err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Minute))
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return fmt.Errorf("receiver did not confirm: %w", err)
	}
	reply = strings.TrimSpace(reply)
	if !strings.HasPrefix(reply, "OK ") {
		return fmt.Errorf("receiver rejected the copy: %s", strings.TrimPrefix(reply, "ERR "))
	}
	var gotSum string
	var gotN int64
	_, _ = fmt.Sscanf(reply, "OK %s %d", &gotSum, &gotN)
	if gotSum != sum || gotN != cw.n {
		return errors.New("receiver confirmed a different checksum")
	}
	return printResult(transferResult{Bytes: cw.n, SHA256: sum})
}

// printResult is how the container that copies tells the agent what it did.
func printResult(res transferResult) error {
	out, err := json.Marshal(res)
	fmt.Println(string(out))
	return err
}
