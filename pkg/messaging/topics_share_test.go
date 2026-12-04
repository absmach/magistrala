// Copyright (c) Abstract Machines
// SPDX-License-Identifier: Apache-2.0

package messaging_test

import (
	"testing"

	"github.com/absmach/magistrala/pkg/messaging"
	"github.com/stretchr/testify/assert"
)

func TestParseSubscribeTopicSharedSubscription(t *testing.T) {
	const (
		ws = "5276ef7f-eb6b-4a14-a618-1fb7bb75e5d7"
		ch = "3cafd258-2404-43dc-a306-976c6940f70c"
	)
	cases := []struct {
		desc     string
		topic    string
		subtopic string
		err      error
	}{
		{desc: "plain filter", topic: "m/" + ws + "/c/" + ch + "/a/#", subtopic: "a/#"},
		{desc: "shared filter", topic: "$share/billing/m/" + ws + "/c/" + ch + "/a/#", subtopic: "a/#"},
		{desc: "shared filter without subtopic", topic: "$share/g/m/" + ws + "/c/" + ch},
		{desc: "shared without filter", topic: "$share/billing", err: messaging.ErrMalformedTopic},
		{desc: "shared with empty group", topic: "$share//m/" + ws + "/c/" + ch, err: messaging.ErrMalformedTopic},
		{desc: "shared with wildcard group", topic: "$share/+/m/" + ws + "/c/" + ch, err: messaging.ErrMalformedTopic},
		{desc: "shared non-magistrala filter", topic: "$share/g/other/topic", err: messaging.ErrMalformedTopic},
	}
	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			gotWS, gotCh, subtopic, _, err := messaging.ParseSubscribeTopic(tc.topic)
			if tc.err != nil {
				assert.ErrorIs(t, err, tc.err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, ws, gotWS)
			assert.Equal(t, ch, gotCh)
			assert.Equal(t, tc.subtopic, subtopic)
		})
	}
}
