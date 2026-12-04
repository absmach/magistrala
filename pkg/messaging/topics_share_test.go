// Copyright (c) Abstract Machines
// SPDX-License-Identifier: Apache-2.0

package messaging_test

import (
	"testing"

	"github.com/absmach/magistrala/pkg/messaging"
	"github.com/stretchr/testify/assert"
)

const (
	shareTestWorkspace = "5276ef7f-eb6b-4a14-a618-1fb7bb75e5d7"
	shareTestChannel   = "3cafd258-2404-43dc-a306-976c6940f70c"
	shareTestFilter    = "m/" + shareTestWorkspace + "/c/" + shareTestChannel
)

func TestSplitSharedFilter(t *testing.T) {
	cases := []struct {
		desc   string
		topic  string
		prefix string
		filter string
		err    error
	}{
		{desc: "plain filter", topic: shareTestFilter + "/a/#", filter: shareTestFilter + "/a/#"},
		{desc: "shared filter", topic: "$share/billing/" + shareTestFilter + "/a/#", prefix: "$share/billing/", filter: shareTestFilter + "/a/#"},
		{desc: "shared filter unwraps once", topic: "$share/g1/$share/g2/" + shareTestFilter, prefix: "$share/g1/", filter: "$share/g2/" + shareTestFilter},
		{desc: "shared without filter", topic: "$share/billing", err: messaging.ErrMalformedTopic},
		{desc: "shared with empty group", topic: "$share//" + shareTestFilter, err: messaging.ErrMalformedTopic},
		{desc: "shared with wildcard group", topic: "$share/+/" + shareTestFilter, err: messaging.ErrMalformedTopic},
	}
	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			prefix, filter, err := messaging.SplitSharedFilter(tc.topic)
			if tc.err != nil {
				assert.ErrorIs(t, err, tc.err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tc.prefix, prefix)
			assert.Equal(t, tc.filter, filter)
		})
	}
}

// ParseSubscribeTopic does not know the protocol, so it parses literally: a
// "$share/" prefix is part of the name and fails the topic grammar. Only a
// caller that knows the filter is MQTT may unwrap it first.
func TestParseSubscribeTopicIsLiteral(t *testing.T) {
	cases := []struct {
		desc     string
		topic    string
		subtopic string
		err      error
	}{
		{desc: "plain filter", topic: shareTestFilter + "/a/#", subtopic: "a/#"},
		{desc: "shared-shaped name", topic: "$share/billing/" + shareTestFilter + "/a/#", err: messaging.ErrMalformedTopic},
	}
	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			ws, ch, subtopic, _, err := messaging.ParseSubscribeTopic(tc.topic)
			if tc.err != nil {
				assert.ErrorIs(t, err, tc.err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, shareTestWorkspace, ws)
			assert.Equal(t, shareTestChannel, ch)
			assert.Equal(t, tc.subtopic, subtopic)
		})
	}
}
