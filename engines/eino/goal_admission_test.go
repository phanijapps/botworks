package eino

import (
	"sync"
	"testing"
)

func TestGoalAdmissionReviewQuiescesAndReopens(t *testing.T) {
	var gate goalAdmission
	done, err := gate.enter()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gate.beginReview(); err == nil {
		t.Fatal("review began with work in flight")
	}
	done()
	done()
	finish, err := gate.beginReview()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gate.enter(); err == nil {
		t.Fatal("work entered during review")
	}
	finish(false)
	done, err = gate.enter()
	if err != nil {
		t.Fatal(err)
	}
	done()
	finish, err = gate.beginReview()
	if err != nil {
		t.Fatal(err)
	}
	finish(true)
	if _, err := gate.enter(); err == nil {
		t.Fatal("work entered after stop")
	}
}

func TestGoalAdmissionConcurrentEntryAndReview(t *testing.T) {
	var gate goalAdmission
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			if done, err := gate.enter(); err == nil {
				done()
			}
		})
	}
	wg.Wait()
	finish, err := gate.beginReview()
	if err != nil {
		t.Fatal(err)
	}
	finish(true)
}

func TestGoalAdmissionRejectsReviewWhileParallelWorkRuns(t *testing.T) {
	var gate goalAdmission
	entered, release, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		done, err := gate.enter()
		if err != nil {
			close(exited)
			return
		}
		close(entered)
		<-release
		done()
		close(exited)
	}()
	<-entered
	if _, err := gate.beginReview(); err == nil {
		t.Fatal("review began before parallel work completed")
	}
	close(release)
	<-exited
	finish, err := gate.beginReview()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gate.enter(); err == nil {
		t.Fatal("late work entered during assessment")
	}
	finish(false)
}

func TestReviewCommitSerializesConcurrentSteer(t *testing.T) {
	var gate goalAdmission
	finish, err := gate.beginReview()
	if err != nil {
		t.Fatal(err)
	}
	entered, release, committed := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() { committed <- gate.commitUnsteered(func() error { close(entered); <-release; return nil }) }()
	<-entered
	steer := make(chan bool, 1)
	go func() { steer <- gate.noteSteer() }()
	close(release)
	if err := <-committed; err != nil {
		t.Fatal(err)
	}
	if <-steer {
		t.Fatal("steer acknowledged after stop committed")
	}
	finish(false)
	if !gate.isStopped() {
		t.Fatal("cleanup reopened committed stop")
	}
}
