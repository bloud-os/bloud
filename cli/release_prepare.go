// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"strings"
	"time"
)

// prepare cuts the parts of a release nobody wrote by hand: the version, the
// changelog section gathered from the merged pull requests, the commit, and the
// tag. It runs only for `release publish --yes`, so the release is one command.
//
// It refuses a dirty tree first. The commit it makes must carry the changelog
// and nothing else, and a release commit that swept up someone's work in
// progress cannot be taken back once the tag points at it.
func (env releaseEnv) prepare(r *releaseRun) error {
	if problems := env.treeProblem(r.allowDirty); len(problems) > 0 {
		return fmt.Errorf("%s", problems[0])
	}
	doc, err := readChangelog(env.root)
	if err != nil {
		return err
	}
	if _, ok := doc.find(r.version); ok {
		return nil
	}
	since, err := newestVersionTag(env.run, env.root)
	if err != nil {
		return err
	}
	result, err := collectRelease(collectOptions{
		root:    env.root,
		run:     env.run,
		version: r.version,
		since:   since,
		now:     time.Now(),
		read:    env.readPR,
	})
	if err != nil {
		return err
	}
	if err := writeChangelog(env.root, insertRelease(doc, result.Release)); err != nil {
		return err
	}
	for _, step := range [][]string{
		{"add", changelogFile},
		{"commit", "-m", "release: " + r.version},
		{"tag", r.version},
	} {
		if _, err := env.run("git", append([]string{"-C", env.root}, step...)...); err != nil {
			return fmt.Errorf("git %s: %w", strings.Join(step, " "), err)
		}
	}
	log(fmt.Sprintf("Cut [%s] in %s, committed it, and tagged %s", r.version, changelogFile, r.version))
	return nil
}

// needsPrepare reports whether a run still has to cut its own section. The plan
// prints it, so `publish` without `--yes` says what it would write.
func (env releaseEnv) needsPrepare(r releaseRun) bool {
	doc, err := readChangelog(env.root)
	if err != nil {
		return false
	}
	_, ok := doc.find(r.version)
	return !ok
}
