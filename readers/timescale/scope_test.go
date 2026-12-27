// Copyright (c) Abstract Machines
// SPDX-License-Identifier: Apache-2.0

package timescale_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	twriter "github.com/absmach/magistrala/consumers/writers/timescale"
	"github.com/absmach/magistrala/pkg/testsutil"
	"github.com/absmach/magistrala/pkg/transformers/senml"
	"github.com/absmach/magistrala/readers"
	treader "github.com/absmach/magistrala/readers/timescale"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadWithDeviceScope exercises the authorization boundary against a real
// table, on the row shapes that make the OR necessary: a device publishing for
// itself is named by publisher and carries no device_id at all, while a device a
// gateway relays for is named by device_id and carries the gateway's publisher.
// A scope that AND'd the two would return neither.
func TestReadWithDeviceScope(t *testing.T) {
	writer := twriter.New(db)
	reader := treader.New(db)

	chanID := testsutil.GenerateUUID(t)
	meter1UUID := testsutil.GenerateUUID(t)
	meter3UUID := testsutil.GenerateUUID(t)
	gatewayUUID := testsutil.GenerateUUID(t)

	const (
		meter1Serial = "Meter.1-01:X"
		meter2Serial = "Meter.2-02:Y"
		meter3Serial = "Meter.3-03:Z"
		orphanSerial = "UNREGISTERED-99"
	)

	now := float64(time.Now().Unix())
	msg := func(i int, publisher, deviceID string) senml.Message {
		return senml.Message{
			Channel:   chanID,
			Publisher: publisher,
			Protocol:  mqttProt,
			Name:      fmt.Sprintf("reading-%d", i),
			Time:      now + float64(i),
			Value:     &v,
			DeviceId:  deviceID,
		}
	}

	// meter 1 publishes for itself: no bn in scope, so no device_id.
	direct := []senml.Message{msg(0, meter1UUID, ""), msg(1, meter1UUID, "")}
	// meters 2 and 3 are relayed by a gateway: the gateway owns the publisher id.
	relayed2 := []senml.Message{msg(2, gatewayUUID, meter2Serial)}
	relayed3 := []senml.Message{msg(3, gatewayUUID, meter3Serial), msg(4, gatewayUUID, meter3Serial)}
	// a serial with no device entity at all.
	orphan := []senml.Message{msg(5, gatewayUUID, orphanSerial)}

	all := append(append(append(append([]senml.Message{}, direct...), relayed2...), relayed3...), orphan...)
	require.Nil(t, writer.ConsumeBlocking(context.TODO(), all))

	// The customer of the PRD's worked example: granted meters 1 and 3.
	customerScope := &readers.DeviceScope{
		PublisherIDs: []string{meter1UUID, meter3UUID},
		DeviceIDs:    []string{meter1Serial, meter3Serial},
	}

	cases := []struct {
		desc     string
		pageMeta readers.PageMetadata
		expected []senml.Message
	}{
		{
			desc:     "no scope leaves the read unbounded",
			pageMeta: readers.PageMetadata{Offset: 0, Limit: 100},
			expected: all,
		},
		{
			desc:     "a granted customer reads their own devices by either identity",
			pageMeta: readers.PageMetadata{Offset: 0, Limit: 100, DeviceScope: customerScope},
			expected: append(append([]senml.Message{}, direct...), relayed3...),
		},
		{
			desc:     "an empty scope matches nothing rather than everything",
			pageMeta: readers.PageMetadata{Offset: 0, Limit: 100, DeviceScope: &readers.DeviceScope{}},
			expected: nil,
		},
		{
			desc: "a scope with only the publisher projection reaches direct rows only",
			pageMeta: readers.PageMetadata{Offset: 0, Limit: 100, DeviceScope: &readers.DeviceScope{
				PublisherIDs: []string{meter1UUID},
			}},
			expected: direct,
		},
		{
			desc: "a scope with only the serial projection reaches relayed rows only",
			pageMeta: readers.PageMetadata{Offset: 0, Limit: 100, DeviceScope: &readers.DeviceScope{
				DeviceIDs: []string{meter3Serial},
			}},
			expected: relayed3,
		},
		{
			desc: "the caller's own device filter narrows within the scope",
			pageMeta: readers.PageMetadata{
				Offset:      0,
				Limit:       100,
				DeviceScope: customerScope,
				DeviceIDs:   []string{meter3Serial},
			},
			expected: relayed3,
		},
		{
			desc: "the caller's own publisher filter narrows within the scope",
			pageMeta: readers.PageMetadata{
				Offset:      0,
				Limit:       100,
				DeviceScope: customerScope,
				Publishers:  []string{meter1UUID},
			},
			expected: direct,
		},
		{
			desc:     "orphan rows are outside every customer scope",
			pageMeta: readers.PageMetadata{Offset: 0, Limit: 100, DeviceScope: customerScope, DeviceIDs: []string{orphanSerial}},
			expected: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			page, err := reader.ReadAll(chanID, tc.pageMeta)
			assert.Nil(t, err, fmt.Sprintf("expected no error got %s", err))
			assert.ElementsMatch(t, fromSenml(tc.expected), page.Messages)
			assert.Equal(t, uint64(len(tc.expected)), page.Total)
		})
	}

	t.Run("scope bounds total under pagination too", func(t *testing.T) {
		page, err := reader.ReadAll(chanID, readers.PageMetadata{Offset: 0, Limit: 1, DeviceScope: customerScope})
		assert.Nil(t, err, fmt.Sprintf("expected no error got %s", err))
		assert.Len(t, page.Messages, 1)
		assert.Equal(t, uint64(len(direct)+len(relayed3)), page.Total)
	})
}

// TestReadWithDeviceScopeSelfPublishedBaseName is a regression test for R1: a
// device publishing for itself in ordinary SenML style — a bn on its own
// records — populates device_id with whatever base name it chose, which need
// not relate to its registered serial at all. Before the fix that row matched
// neither the publisher leg (device_id was no longer "") nor the device_id
// leg (the base name is not a registered serial), so the row vanished from
// its own owner's read even though nothing was actually relayed.
func TestReadWithDeviceScopeSelfPublishedBaseName(t *testing.T) {
	writer := twriter.New(db)
	reader := treader.New(db)

	chanID := testsutil.GenerateUUID(t)
	deviceUUID := testsutil.GenerateUUID(t)
	gatewayUUID := testsutil.GenerateUUID(t)

	const (
		deviceSerial  = "SN-12345"
		gatewaySerial = "SN-GW-1"
		baseName      = "urn:dev:ow:10e2073a01080063:"
	)

	now := float64(time.Now().Unix())
	// The device publishes for itself, but its own SenML pack carries a bn —
	// the ordinary way to write SenML — which the transformer accumulates
	// into device_id (MG-06) even though no gateway is involved.
	selfPublished := []senml.Message{{
		Channel:   chanID,
		Publisher: deviceUUID,
		Protocol:  mqttProt,
		Name:      "temp",
		Time:      now,
		Value:     &v,
		DeviceId:  baseName,
	}}
	// The gateway relays for a different device — this must stay unreachable
	// to a caller who does not also hold that device, exactly as before.
	relayedForOther := []senml.Message{{
		Channel:   chanID,
		Publisher: gatewayUUID,
		Protocol:  mqttProt,
		Name:      "temp",
		Time:      now + 1,
		Value:     &v,
		DeviceId:  "SOME-OTHER-DEVICE-SERIAL",
	}}

	require.Nil(t, writer.ConsumeBlocking(context.TODO(), append(append([]senml.Message{}, selfPublished...), relayedForOther...)))

	cases := []struct {
		desc     string
		scope    *readers.DeviceScope
		expected []senml.Message
	}{
		{
			desc: "the device's own bn does not hide its self-published rows from its owner",
			scope: &readers.DeviceScope{
				PublisherIDs:     []string{deviceUUID},
				SelfPublisherIDs: []string{deviceUUID},
				DeviceIDs:        []string{deviceSerial},
			},
			expected: selfPublished,
		},
		{
			desc: "a gateway-flagged publisher does not get unconditional trust, even if held",
			scope: &readers.DeviceScope{
				PublisherIDs: []string{gatewayUUID},
				// SelfPublisherIDs deliberately omits gatewayUUID: it is flagged
				// is_gateway, so readauthz.go never places it here.
				DeviceIDs: []string{gatewaySerial},
			},
			expected: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			page, err := reader.ReadAll(chanID, readers.PageMetadata{Offset: 0, Limit: 100, DeviceScope: tc.scope})
			assert.Nil(t, err, fmt.Sprintf("expected no error got %s", err))
			assert.ElementsMatch(t, fromSenml(tc.expected), page.Messages)
		})
	}
}

// The API refuses such values. Should one get here all the same, it must not
// take the caller's scope away with it.
func TestReadByUnusableValueKeepsScope(t *testing.T) {
	chanID, mine, theirs := testsutil.GenerateUUID(t), testsutil.GenerateUUID(t), testsutil.GenerateUUID(t)
	now := float64(time.Now().Unix())
	require.Nil(t, twriter.New(db).ConsumeBlocking(context.TODO(), []senml.Message{
		{Channel: chanID, Publisher: mine, Protocol: mqttProt, Name: "a", Time: now, Value: &v},
		{Channel: chanID, Publisher: theirs, Protocol: mqttProt, Name: "b", Time: now + 1, Value: &v},
	}))
	scope := &readers.DeviceScope{PublisherIDs: []string{mine}, SelfPublisherIDs: []string{mine}}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		page, err := treader.New(db).ReadAll(chanID, readers.PageMetadata{Limit: 10, Value: value, DeviceScope: scope})
		require.Nil(t, err)
		assert.Empty(t, page.Messages, "value %v", value)
		assert.Zero(t, page.Total, "value %v", value)
	}
}
