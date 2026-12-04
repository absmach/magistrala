// Copyright (c) Abstract Machines
// SPDX-License-Identifier: Apache-2.0

package grpc

import (
	"context"
	"sync"
	"testing"

	"connectrpc.com/connect"
	authv1 "github.com/absmach/fluxmq/pkg/proto/auth/v1"
	"github.com/absmach/magistrala/pkg/atom"
	"github.com/absmach/magistrala/pkg/messaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	protoTestWorkspace = "26ad5c3f-cd91-4ff0-9685-0c3115643174"
	protoTestChannel   = "cdc8f55f-0c54-4a9f-b4aa-8c69d4a8ce15"
	protoTestFilter    = "m/" + protoTestWorkspace + "/c/" + protoTestChannel + "/messages"
	protoTestShared    = "$share/g1/" + protoTestFilter
)

// lookupRecordingParser parses with the real static parsers and records each
// channel it would then resolve, standing in for the resolver lookup.
type lookupRecordingParser struct {
	mu      sync.Mutex
	lookups []string
}

func (p *lookupRecordingParser) ParsePublishTopic(_ context.Context, topic string, _ bool) (string, string, string, messaging.TopicType, error) {
	return p.record(messaging.ParsePublishTopic(topic))
}

func (p *lookupRecordingParser) ParseSubscribeTopic(_ context.Context, topic string, _ bool) (string, string, string, messaging.TopicType, error) {
	return p.record(messaging.ParseSubscribeTopic(topic))
}

func (p *lookupRecordingParser) record(ws, ch, subtopic string, topicType messaging.TopicType, err error) (string, string, string, messaging.TopicType, error) {
	if err == nil {
		p.mu.Lock()
		p.lookups = append(p.lookups, ws+"/"+ch)
		p.mu.Unlock()
	}
	return ws, ch, subtopic, topicType, err
}

// recordingAtom allows every request and records the channel it was asked about.
type recordingAtom struct {
	mu       sync.Mutex
	channels []string
}

func (a *recordingAtom) CheckAuthz(_ context.Context, req atom.AuthzRequest) (atom.AuthzResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.channels = append(a.channels, req.Context["workspace_id"].(string)+"/"+req.ObjectID)
	return atom.AuthzResponse{Allowed: true}, nil
}

// The broker sends the post-hook topic as the client named it, with the
// protocol it arrived over. Only an MQTT subscription is unwrapped; the same
// bytes from any other protocol are a literal name and are denied before any
// channel or Atom lookup.
func TestAuthorizeInterpretsSharePrefixByProtocol(t *testing.T) {
	const channel = protoTestWorkspace + "/" + protoTestChannel
	cases := []struct {
		desc       string
		topic      string
		action     authv1.Action
		protocol   authv1.Protocol
		authorized bool
	}{
		{desc: "subscribe/mqtt/shared filter checks inner channel", topic: protoTestShared, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_MQTT, authorized: true},
		{desc: "subscribe/amqp 1.0/same bytes denied", topic: protoTestShared, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_AMQP_1_0},
		{desc: "subscribe/amqp 0.9.1/same bytes denied", topic: protoTestShared, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_AMQP_0_9_1},
		{desc: "subscribe/unspecified/same bytes denied", topic: protoTestShared, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_UNSPECIFIED},
		{desc: "subscribe/unknown protocol/same bytes denied", topic: protoTestShared, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol(99)},
		{desc: "subscribe/unspecified/plain channel allowed", topic: protoTestFilter, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_UNSPECIFIED, authorized: true},
		{desc: "subscribe/mqtt/plain channel allowed", topic: protoTestFilter, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_MQTT, authorized: true},
		{desc: "subscribe/mqtt/malformed wrapper denied", topic: "$share/g1", action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_MQTT},
		{desc: "subscribe/mqtt/empty group denied", topic: "$share//" + protoTestFilter, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_MQTT},
		{desc: "subscribe/mqtt/unwraps only once", topic: "$share/g1/" + protoTestShared, action: authv1.Action_ACTION_SUBSCRIBE, protocol: authv1.Protocol_PROTOCOL_MQTT},
		{desc: "publish/mqtt/wrapped topic denied", topic: protoTestShared, action: authv1.Action_ACTION_PUBLISH, protocol: authv1.Protocol_PROTOCOL_MQTT},
	}
	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			parser := &lookupRecordingParser{}
			atomAuthz := &recordingAtom{}
			srv := NewServer(nil, nil, parser, atomAuthz).(*connectServer)

			res, err := srv.Authorize(context.Background(), connect.NewRequest(&authv1.AuthzReq{
				ExternalId: "64d6bc95-b313-4412-9369-299543d9c63b",
				Topic:      tc.topic,
				Action:     tc.action,
				Protocol:   tc.protocol,
			}))

			require.NoError(t, err)
			assert.Equal(t, tc.authorized, res.Msg.GetAuthorized())
			if tc.authorized {
				assert.Equal(t, []string{channel}, parser.lookups, "channel lookup")
				assert.Equal(t, []string{channel}, atomAuthz.channels, "atom check")
				return
			}
			assert.Empty(t, parser.lookups, "denied name reached a channel lookup")
			assert.Empty(t, atomAuthz.channels, "denied name reached atom")
		})
	}
}
