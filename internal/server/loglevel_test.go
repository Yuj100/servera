package server

import "testing"

func TestLevelOf(t *testing.T) {
	cases := map[string][]string{
		LevelError: {
			// The level a logger puts in front.
			"ERROR: relation does not exist",
			"2026-12-08 08:31:15 UTC [58] ERROR:  relation \"x\" does not exist",
			"2026-12-15 14:28:49.370 UTC [91675] FATAL:  terminating connection due to administrator command",
			"2026/12/08 08:31:15 [error] 29#29: *1 connect() failed (111: Connection refused)",
			"[Mon Dec 08 08:31:15.123 2026] [core:error] [pid 1] File does not exist",
			"2026/12/08 08:31:15.123\tERROR\thttp.log.error\tdial tcp: refused",
			"2026-12-08 08:31:15,123 - app - ERROR - no such table",
			"ERROR:root:no such table",
			"[2026-12-08 08:31:15,123: ERROR/MainProcess] Task raised unexpected",
			"2026-12-08 08:31:15.123 | ERROR    | __main__:<module>:3 - no such table",
			"2026-12-08T08:31:15.123Z ERROR 1 --- [main] o.s.b.d.LoggingFailureAnalysisReporter :",
			"[Nest] 1  - 12/08/2026, 8:31:15 AM   ERROR [ExceptionsHandler] Cannot read properties of undefined",
			"[2026-12-08 08:31:15] production.ERROR: SQLSTATE[HY000] [2002] Connection refused",
			"[08:31:15 ERR] Unhandled",
			"8:31AM ERR upstream closed error=\"EOF\"",
			"ERRO[0000] cannot open",
			"time=2026-12-08T08:31:15Z level=ERROR msg=\"cannot open\"",
			"api-1  | {\"level\":\"error\",\"msg\":\"cut off",
			"E1208 08:31:15.123456       1 reflector.go:126] failed to list",
			"E, [2026-12-08T08:31:15.123456 #1] ERROR -- : no such table",
			"2026/12/08 08:31:15 cmd/web.go:242:runWeb() [E] cannot bind",
			"2026.12.08 08:31:15.123 [ 1 ] {} <Error> Application: no such file",
			"fail: Microsoft.AspNetCore.Server.Kestrel[13]",
			"\x1b[31mERROR\x1b[39m cannot bind",
			"[api] Error connecting to redis",
			// Failures that name themselves.
			"panic: runtime error: index out of range",
			"fatal error: all goroutines are asleep - deadlock!",
			"thread 'main' panicked at src/main.rs:2:5:",
			"Traceback (most recent call last):",
			"ValueError: invalid literal for int()",
			"psycopg2.OperationalError: connection refused",
			"Caused by: java.io.IOException: closed",
			"Exception in thread \"main\" java.lang.IllegalStateException: no",
			"Unhandled exception. System.InvalidOperationException: no",
			"ActionController::RoutingError (No route matches [GET] \"/x\"):",
			"** (RuntimeError) oops",
			"Failed to connect Error: connect ECONNREFUSED 127.0.0.1:5432",
			"Uncaught TypeError [ERR_INVALID_ARG_TYPE]: The \"x\" argument must be a string",
			"Postgres pool client error: terminating connection due to administrator command",
			"error: boom at start",
			"[08-Dec-2026 08:31:15 UTC] PHP Fatal error:  Uncaught Error: no",
			// Builds.
			"npm ERR! code ELIFECYCLE",
			"npm error code ELIFECYCLE",
			"#12 1.234 npm error code ELIFECYCLE",
			" ERR_PNPM_OUTDATED_LOCKFILE  Cannot install with \"frozen-lockfile\"",
			"error Command failed with exit code 1.",
			"src/x.ts(3,5): error TS2322: Type 'string' is not assignable",
			"src/x.ts:3:5 - error TS2322: Type 'string' is not assignable",
			"error[E0308]: mismatched types",
			"main.c:3:5: error: expected ';'",
			"  3:5  error  'x' is not defined  no-undef",
			"ERROR: failed to solve: process \"/bin/sh -c npm run build\" did not complete successfully",
			"E: Unable to locate package nope",
			"FAIL src/x.test.ts",
			"--- FAIL: TestX (0.00s)",
			"✖ the container exited with code 1",
		},
		LevelWarn: {
			"warning: disk almost full",
			"[Warning] Aborted connection 4 to db: 'unconnected'",
			"[WARN  tini (7)] Tini is not running as PID 1",
			"7:M 22 Dec 2026 01:27:06.108 # Warning, detected child with unmatched pid: 13",
			"1:M 22 Dec 2026 01:27:06.108 # WARNING overcommit_memory is set to 0!",
			"initdb: warning: enabling \"trust\" authentication for local connections",
			"npm warn deprecated inflight@1.0.6: This module is not supported",
			"(node:8) DeprecationWarning: Calling client.query() is deprecated",
			"WARN: got ERROR from upstream",
		},
		LevelInfo: {
			// Written to stderr by healthy programs.
			"2026/12/18 03:27:03 Starting up on port 80",
			"2026-12-08 08:31:15 UTC [58] LOG:  checkpoint starting: time",
			"2026-12-22T01:25:53.800465Z 0 [System] [MY-010116] [Server] mysqld (mysqld 9.7.4) starting as process 129",
			"2026-12-18 15:40:11 0 [Note] mariadbd: ready for connections.",
			"[2026-12-08 08:31:15 +0000] [1] [INFO] Listening at: http://0.0.0.0:8000 (1)",
			"INFO:     127.0.0.1:1234 - \"GET / HTTP/1.1\" 500 Internal Server Error",
			"Prisma schema loaded from prisma/schema.prisma.",
			"something went wrong",
			"",
			// The words of an error where they are none.
			"INFO request done error=nil",
			"I, [2026-12-08T08:31:15.123456 #1]  INFO -- : Completed 500 Internal Server Error in 12ms",
			"10.0.0.1 - - [08/Dec/2026:08:31:15 +0000] \"GET /error HTTP/1.1\" 200 12",
			"7:M 19 Dec 2026 22:59:29.349 * <bf> \t{ bf-error-rate       :      0.01 }",
			"Error handler registered",
			"Log level: ERROR",
			"LOG_LEVEL=ERROR",
			"  error: null,",
			"{ data: [], error: undefined }",
			"Finished with 0 errors",
			"1 | if (late) throw new Error('boom at start');",
			// What carries on the line before.
			"    at new NodeError (node:internal/errors:405:5)",
			"\tselect 'ERROR: x' from generate_series(1, 420) i",
			"2026-12-22 01:26:36.074 UTC [135] STATEMENT:  select * from t where error: 'ERROR'",
			"2026-12-22 01:26:49.682 UTC [150] DETAIL:  Key (error)=(32) is not present in table \"users\".",
		},
		LevelDebug: {
			"DEBUG: cache miss",
			"[debug] cache miss",
			"dbug: Microsoft.Extensions.Hosting[1]",
			"level=trace msg=\"error: x\"",
		},
	}
	for want, lines := range cases {
		for _, line := range lines {
			if got := levelOf(line); got != want {
				t.Errorf("%q: got %s, want %s", line, got, want)
			}
		}
	}
}

func TestNormalizeLevel(t *testing.T) {
	for in, want := range map[any]string{
		"ERROR": LevelError, " Fatal ": LevelError, "warning": LevelWarn, "notice": LevelInfo, "banana": LevelInfo, "trace": LevelDebug, "": "",
		60.0: LevelError, 40.0: LevelWarn, 30.0: LevelInfo, 10.0: LevelDebug, true: "",
	} {
		if got := normalizeLevel(in); got != want {
			t.Errorf("%v: got %q, want %q", in, got, want)
		}
	}
}

func BenchmarkLevelOf(b *testing.B) {
	line := "2026-12-22T01:25:53.800465Z 0 [System] [MY-010116] [Server] /usr/sbin/mysqld (mysqld 9.7.4) starting as process 129"
	for b.Loop() {
		levelOf(line)
	}
}
