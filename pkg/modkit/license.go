package modkit

import (
	"context"
	"errors"

	"iptv/pkg/lease"
)

// VerifyLicense 在独立部署模式下始终返回已授权。
func VerifyLicense(_ context.Context, module string) (License, error) {
	return License{
		Module:   module,
		Paid:     false,
		Licensed: true,
	}, nil
}

// CloudResources 在独立部署模式下暂不连接云平台。
func CloudResources(_ context.Context) (lease.Resources, error) {
	return lease.Resources{}, errors.New("standalone mode: cloud resources disabled")
}
