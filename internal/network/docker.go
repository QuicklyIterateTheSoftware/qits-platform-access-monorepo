package network

import (
	"context"
	"errors"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

const (
	// container and volume are the companion. The volume keeps its key.
	container = "qits-network-access-companion"
	volume    = container
	// publish is this machine only: the companion's proxy asks nobody for a
	// login.
	publish = "127.0.0.1:47813:47813"

	// notReady is the exit code for Docker itself or its registry login.
	notReady = 3
)

// The time a docker call may take: a pull may move a whole image.
const (
	dockerLimit = time.Minute
	pullLimit   = 10 * time.Minute
)

type docker struct {
	path  string
	env   platform.Env
	apart bool // Ctrl-C ends none of its calls halfway
}

// dockerOf is docker on the PATH, or exit code 3.
func dockerOf(env platform.Env) (docker, error) {
	path := program.Find(env, "docker")
	if path == "" {
		return docker{}, &failure.Error{Message: "There is no docker on PATH: install or start Docker.", Exit: notReady}
	}
	return docker{path: path, env: env}, nil
}

func line(args []string) string { return program.Line(append([]string{"docker"}, args...)...) }

// try runs docker. Any exit code is a Result.
func (d docker) try(ctx context.Context, limit time.Duration, stdin string, args ...string) (program.Result, error) {
	ran, err := program.Run(ctx, program.Command{Args: append([]string{d.path}, args...), Env: d.env, Stdin: stdin, Limit: limit, Apart: d.apart})
	switch {
	case errors.Is(err, program.ErrTimeout):
		return ran, failure.Failedf("`%s` did not finish within %d s and was stopped.", line(args), int(limit.Seconds()))
	case ctx.Err() != nil:
		return ran, ctx.Err()
	case err != nil:
		return ran, &failure.Error{Message: "Cannot run docker: " + err.Error() + ". Install or start Docker.", Exit: notReady}
	}
	return ran, nil
}

// must is try, but any exit code except 0 is an error.
func (d docker) must(ctx context.Context, stdin string, args ...string) (program.Result, error) {
	ran, err := d.try(ctx, dockerLimit, stdin, args...)
	if err == nil && !ran.OK() {
		err = failed(args, ran)
	}
	return ran, err
}

func failed(args []string, ran program.Result) error {
	said := ran.Said()
	if said != "" {
		said = ": " + said
	}
	return failure.Failedf("`%s` failed (exit code %d)%s", line(args), ran.Exit, said)
}

// has says whether Docker has the image.
func (d docker) has(ctx context.Context, image string) (bool, error) {
	ran, err := d.try(ctx, dockerLimit, "", "image", "inspect", image)
	return ran.OK(), err
}

// load loads an archive that must hold the image.
func (d docker) load(ctx context.Context, archive, image, from string) error {
	args := []string{"load", "-i", archive}
	ran, err := d.try(ctx, pullLimit, "", args...)
	if err != nil {
		return err
	}
	if !ran.OK() {
		return failed(args, ran)
	}
	there, err := d.has(ctx, image)
	if err == nil && !there {
		err = failure.Failedf("`docker load` took %s, yet `%s` does not find %s.", from, line([]string{"image", "inspect", image}), image)
	}
	return err
}

// ready says that Docker answers.
func ready(ctx context.Context, env platform.Env) (docker, error) {
	d, err := dockerOf(env)
	if err != nil {
		return d, err
	}
	ran, err := d.try(ctx, dockerLimit, "", "version")
	if err == nil && !ran.OK() {
		err = &failure.Error{Message: "Docker does not answer (`docker version`: " + ran.Said() + "): install or start Docker.", Exit: notReady}
	}
	return d, err
}
