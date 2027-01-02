package process

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
)

// modelEnvNames is the ARGOS_MODEL_ENV entry: the names of the model's own
// variables. A launcher that runs the model elsewhere (remote-llama over SSH,
// docker-llama) passes those on; the rest of Argos's environment stays here.
func modelEnvNames(env []string) string {
	names := make([]string, 0, len(env))
	for _, e := range env {
		if name, _, ok := strings.Cut(e, "="); ok {
			names = append(names, name)
		}
	}
	return "ARGOS_MODEL_ENV=" + strings.Join(names, " ")
}

// LaunchEnvPolicy, when set, rewrites a model's launch environment just before
// the upstream command is started.
//
// It exists so a higher layer can apply runtime decisions that depend on live
// state — for example binding a model to whichever GPU currently has enough
// free VRAM — without the process package having to know anything about GPUs,
// modes or hardware. argv is the already-expanded command, so a policy can read
// flags such as -m from it; env is the model's configured environment.
//
// Returning a nil slice means "no change"; the caller falls back to the
// configured env.
type LaunchEnvPolicy func(modelID string, argv, env []string) []string

var launchEnvPolicy atomic.Pointer[LaunchEnvPolicy]

// SetLaunchEnvPolicy installs the policy. A nil policy restores the default
// behaviour (the configured env is used verbatim). Called once per Server, so a
// hot config reload simply replaces the previous policy.
func SetLaunchEnvPolicy(fn LaunchEnvPolicy) {
	if fn == nil {
		launchEnvPolicy.Store(nil)
		return
	}
	launchEnvPolicy.Store(&fn)
}

// applyLaunchEnvPolicy runs the installed policy, if any.
func applyLaunchEnvPolicy(modelID string, argv, env []string) []string {
	p := launchEnvPolicy.Load()
	if p == nil {
		return env
	}
	out := (*p)(modelID, argv, env)
	if out == nil {
		return env
	}
	return out
}

// LaunchGuard, when set, may refuse a start: a non-nil error stops the command
// from being run. It sees the command and the environment as they will run.
type LaunchGuard func(modelID string, argv, env []string) error

var launchGuard atomic.Pointer[LaunchGuard]

// SetLaunchGuard installs the guard; nil allows every start.
func SetLaunchGuard(fn LaunchGuard) {
	if fn == nil {
		launchGuard.Store(nil)
		return
	}
	launchGuard.Store(&fn)
}

func checkLaunchGuard(modelID string, argv, env []string) error {
	g := launchGuard.Load()
	if g == nil {
		return nil
	}
	return (*g)(modelID, argv, env)
}

// LaunchArgsPolicy, when set, may rewrite a model's command for where it is
// about to run (per-PC settings). env is the launch environment.
type LaunchArgsPolicy func(modelID string, argv, env []string) []string

// LaunchPrepare, when set, runs before the command starts and may take a
// while (copying model files to the PC it runs on). ctx ends when the start
// is cancelled; out is the model's log. An error fails the start.
type LaunchPrepare func(ctx context.Context, modelID string, argv, env []string, out io.Writer) error

var (
	launchArgsPolicy atomic.Pointer[LaunchArgsPolicy]
	launchPrepare    atomic.Pointer[LaunchPrepare]
)

// SetLaunchArgsPolicy installs the policy; nil leaves commands as they are.
func SetLaunchArgsPolicy(fn LaunchArgsPolicy) {
	if fn == nil {
		launchArgsPolicy.Store(nil)
		return
	}
	launchArgsPolicy.Store(&fn)
}

// SetLaunchPrepare installs the step; nil removes it.
func SetLaunchPrepare(fn LaunchPrepare) {
	if fn == nil {
		launchPrepare.Store(nil)
		return
	}
	launchPrepare.Store(&fn)
}
