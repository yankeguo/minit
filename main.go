package main

import (
	"context"
	"fmt"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yankeguo/minit/internal/menv"
	"github.com/yankeguo/minit/internal/mexec"
	"github.com/yankeguo/minit/internal/mlog"
	"github.com/yankeguo/minit/internal/mrunners"
	"github.com/yankeguo/minit/internal/msetups"
	"github.com/yankeguo/minit/internal/munit"
	"github.com/yankeguo/rg"
)

var (
	AppVersion = "unknown"
)

func exit(err *error) {
	if *err == nil {
		return
	}
	_, _ = fmt.Fprintf(os.Stderr, "%s: exited with error: %s\n", "minit", (*err).Error())
	os.Exit(1)
}

func envStr(key string, out *string) {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		*out = val
	}
}

func envBool(key string, out *bool) {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		if b, err := strconv.ParseBool(val); err == nil {
			*out = b
		}
	}
}

func main() {
	var err error
	defer exit(&err)
	defer rg.Guard(&err)

	var (
		optPprofPort = ""
		optUnitDir   = "/etc/minit.d"
		optLogDir    = ""
		optQuickExit bool
	)

	// pprof debugging server (non-critical)
	if envStr("MINIT_PPROF_PORT", &optPprofPort); optPprofPort != "" {
		go func() {
			if pprofErr := http.ListenAndServe(":"+optPprofPort, nil); pprofErr != nil {
				// Log pprof server errors to stderr (logger not yet initialized)
				_, _ = fmt.Fprintf(os.Stderr, "minit: pprof server on port %s failed: %s\n", optPprofPort, pprofErr.Error())
			}
		}()
	}

	envStr("MINIT_UNIT_DIR", &optUnitDir)
	envStr("MINIT_LOG_DIR", &optLogDir)
	envBool("MINIT_QUICK_EXIT", &optQuickExit)

	log := rg.Must(mlog.CreateSimpleLogger(optLogDir, "minit", "minit: "))

	exem := mexec.NewManager()

	log.Print("starting (" + AppVersion + ")")

	// run through setups
	rg.Must0(msetups.Setup(log))

	// load units
	units, skips := rg.Must2(
		munit.Load(
			munit.LoadOptions{
				Args: os.Args[1:],
				Env:  menv.Environ(),
				Dirs: munit.ParseUnitDirPattern(optUnitDir),
			},
		),
	)

	for _, skip := range skips {
		log.Print("unit skipped: " + skip.Name)
	}

	// load runners
	var (
		runnersS []mrunners.Runner
		runnersL []mrunners.Runner
		loggers  []mlog.ProcLogger
	)

	defer func() {
		for _, l := range loggers {
			_ = l.Close()
		}
	}()

	{
		var runners []mrunners.Runner

		// convert units to runners
		for _, unit := range units {
			unitLogger := rg.Must(mlog.CreateSimpleLogger(optLogDir, unit.Name, ""))
			loggers = append(loggers, unitLogger)
			runners = append(
				runners,
				rg.Must(mrunners.Create(mrunners.RunnerOptions{
					Unit:   unit,
					Exec:   exem,
					Logger: unitLogger,
				})),
			)
		}

		// split short runners and long runners
		for _, runner := range runners {
			if runner.Long {
				runnersL = append(runnersL, runner)
			} else {
				runnersS = append(runnersS, runner)
			}
		}
	}

	// execute short runners
	for _, runner := range runnersS {
		if err = runner.Action.Do(context.Background()); err != nil {
			return
		}
	}

	// quick exit
	if len(runnersL) == 0 && optQuickExit {
		log.Printf("no long runners and MINIT_QUICK_EXIT is set")
		return
	}

	// run long runners
	ctx, cancel := context.WithCancel(context.Background())
	wg := &sync.WaitGroup{}
	chErr := make(chan error, 1)

	for _, runner := range runnersL {
		wg.Add(1)
		go func(runner mrunners.Runner) {
			defer wg.Done()
			if err := runner.Action.Do(ctx); err != nil {
				select {
				case chErr <- err:
				default:
				}
			}
		}(runner)
	}

	// wait for signals
	chSig := make(chan os.Signal, 1)
	signal.Notify(chSig, syscall.SIGINT, syscall.SIGTERM)

	var sig os.Signal

	select {
	case sig = <-chSig:
		log.Printf("signal caught: %s", sig.String())
	case err = <-chErr:
		log.Printf("critical error caught: %s", err.Error())
	}
	signal.Stop(chSig)

	if sig == nil {
		sig = syscall.SIGTERM
	}

	// Graceful shutdown sequence:
	// 1. Cancel context to signal all long runners to stop
	cancel()

	// 2. Wait up to 3 seconds for long runners to exit gracefully before signaling child processes
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	timer := time.NewTimer(time.Second * 3)
	select {
	case <-done:
		timer.Stop()
	case <-timer.C:
		// 3. Broadcast signal to all managed child processes
		exem.Signal(sig)
		// 4. Wait for all long runner goroutines to complete
		<-done
	}
}
