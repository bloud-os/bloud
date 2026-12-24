// SPDX-License-Identifier: AGPL-3.0-only

package appclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWaitErrorNamesHTTPStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream exploded"))
	}))
	defer srv.Close()

	c := New(Spec{Name: "app", BaseURL: srv.URL})
	err := c.GET("/probe").
		Wait(StatusIs(http.StatusOK)).
		Within(40 * time.Millisecond).
		Interval(10 * time.Millisecond).
		Do(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
	assert.Contains(t, err.Error(), "upstream exploded")
}

func TestWaitErrorNamesTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(Spec{Name: "app", BaseURL: srv.URL, Timeout: 10 * time.Millisecond})
	c.WithSleeper(func(time.Duration) {})
	err := c.GET("/probe").
		Wait(StatusIs(http.StatusOK)).
		Within(30 * time.Millisecond).
		Do(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timeout")
}

func TestWaitErrorNamesConnectionFailure(t *testing.T) {
	c := New(Spec{Name: "app", BaseURL: "http://127.0.0.1:1"})
	c.WithSleeper(func(time.Duration) {})
	err := c.GET("/probe").
		Wait(StatusIs(http.StatusOK)).
		Within(30 * time.Millisecond).
		Do(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connection failure")
}

func TestWaitErrorNamesWithinTimeoutOnNonReadyStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(Spec{Name: "app", BaseURL: srv.URL})
	err := c.GET("/probe").
		Wait(StatusIs(http.StatusAccepted)).
		Within(25 * time.Millisecond).
		Interval(5 * time.Millisecond).
		Do(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timeout")
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}
