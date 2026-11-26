package domain

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestValidTenant(t *testing.T) {
	for _, ok := range []string{"acme", "store-01", "t_2"} {
		assert.True(t, ValidTenant(ok), ok)
	}
	for _, bad := range []string{"", "../etc", "Acme", "a/b", "-lead", "with space"} {
		assert.False(t, ValidTenant(bad), bad)
	}
}

func TestDomainNamesSorted(t *testing.T) {
	assert.Equal(t, []string{"orders", "payments", "shipments"}, DomainNames())
}

func TestFinalize(t *testing.T) {
	ok := TaskResult{Tenant: "a", Domain: "orders"}
	bad := TaskResult{Tenant: "b", Domain: "orders", Err: "boom"}
	now := time.Now()

	tests := []struct {
		name        string
		tenants     []string
		tasks       []TaskResult
		ctxErr      error
		manifestErr error
		want        JobStatus
	}{
		{"all ok", []string{"a"}, []TaskResult{ok}, nil, nil, JobSucceeded},
		{"some failed", []string{"a", "b"}, []TaskResult{ok, bad}, nil, nil, JobPartial},
		{"all failed", []string{"b"}, []TaskResult{bad}, nil, nil, JobFailed},
		{"cancelled", []string{"a", "b"}, []TaskResult{ok}, context.Canceled, nil, JobCancelled},
		{"manifest failed", []string{"a"}, []TaskResult{ok}, nil, errors.New("s3 down"), JobFailed},
		{"missing tasks", []string{"a", "b"}, []TaskResult{ok}, nil, nil, JobPartial},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j := Job{Tenants: tt.tenants, Domains: []string{"orders"}, Tasks: tt.tasks}
			j.Finalize(now, tt.ctxErr, tt.manifestErr)
			assert.Equal(t, tt.want, j.Status)
			assert.Equal(t, now, j.FinishedAt)
		})
	}
}
