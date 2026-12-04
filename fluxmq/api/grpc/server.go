// Copyright (c) Abstract Machines
// SPDX-License-Identifier: Apache-2.0

package grpc

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	authv1 "github.com/absmach/fluxmq/pkg/proto/auth/v1"
	"github.com/absmach/fluxmq/pkg/proto/auth/v1/authv1connect"
	grpcChannelsV1 "github.com/absmach/magistrala/api/grpc/channels/v1"
	grpcDevicesV1 "github.com/absmach/magistrala/api/grpc/devices/v1"
	apiutil "github.com/absmach/magistrala/api/http/util"
	"github.com/absmach/magistrala/pkg/atom"
	"github.com/absmach/magistrala/pkg/authn"
	"github.com/absmach/magistrala/pkg/connections"
	"github.com/absmach/magistrala/pkg/errors"
	svcerr "github.com/absmach/magistrala/pkg/errors/service"
	"github.com/absmach/magistrala/pkg/messaging"
	"github.com/absmach/magistrala/pkg/policies"
)

var _ authv1connect.AuthServiceHandler = (*connectServer)(nil)

type connectServer struct {
	authv1connect.UnimplementedAuthServiceHandler
	clients  grpcDevicesV1.DevicesServiceClient
	channels grpcChannelsV1.ChannelsServiceClient
	atomAuth atom.Authorizer
	parser   messaging.TopicParser
}

// NewServer creates a FluxMQ AuthService Connect handler that bridges to
// Magistrala's Devices (authn) and Channels (authz) services.
func NewServer(
	clients grpcDevicesV1.DevicesServiceClient,
	channels grpcChannelsV1.ChannelsServiceClient,
	parser messaging.TopicParser,
	atomAuth ...atom.Authorizer,
) authv1connect.AuthServiceHandler {
	var authz atom.Authorizer
	if len(atomAuth) > 0 {
		authz = atomAuth[0]
	}
	return &connectServer{
		clients:  clients,
		channels: channels,
		atomAuth: authz,
		parser:   parser,
	}
}

func (s *connectServer) Authenticate(ctx context.Context, req *connect.Request[authv1.AuthnReq]) (*connect.Response[authv1.AuthnRes], error) {
	username := req.Msg.GetUsername()
	password := req.Msg.GetPassword()

	// Reject empty-username clients early to avoid hitting Atom's rate limiter
	// for an empty identifier, which would trigger the FluxMQ circuit breaker
	// and block all subsequent MQTT connections.
	if username == "" || password == "" {
		return connect.NewResponse(&authv1.AuthnRes{Authenticated: false}), nil
	}

	token := authn.AuthPack(authn.BasicAuth, username, password)
	res, err := s.clients.Authenticate(ctx, &grpcDevicesV1.AuthnReq{Token: token})
	if err != nil {
		if !shouldTryWorkspaceAuth(req.Msg, username, password) {
			return nil, encodeError(err)
		}

		token = authn.AuthPack(authn.WorkspaceAuth, username, password)
		res, err = s.clients.Authenticate(ctx, &grpcDevicesV1.AuthnReq{Token: token})
		if err != nil {
			return nil, encodeError(err)
		}
	}

	return connect.NewResponse(&authv1.AuthnRes{
		Authenticated: res.GetAuthenticated(),
		Id:            res.GetId(),
	}), nil
}

func (s *connectServer) Authorize(ctx context.Context, req *connect.Request[authv1.AuthzReq]) (*connect.Response[authv1.AuthzRes], error) {
	connType := connections.ConnType(req.Msg.GetAction())
	if err := connections.CheckConnType(connType); err != nil {
		return nil, encodeError(err)
	}

	var workspaceID, channelID string
	var topicType messaging.TopicType
	var err error

	switch connType {
	case connections.Publish:
		workspaceID, channelID, _, topicType, err = s.parser.ParsePublishTopic(ctx, req.Msg.GetTopic(), true)
	case connections.Subscribe:
		var filter string
		if filter, err = subscribeFilter(req.Msg); err == nil {
			workspaceID, channelID, _, topicType, err = s.parser.ParseSubscribeTopic(ctx, filter, true)
		}
	}
	if err != nil {
		if shouldDenyAuthorize(err) {
			return connect.NewResponse(&authv1.AuthzRes{Authorized: false}), nil
		}
		return nil, encodeError(err)
	}

	if topicType == messaging.HealthType {
		return connect.NewResponse(&authv1.AuthzRes{Authorized: true}), nil
	}

	if s.atomAuth != nil {
		action := "subscribe"
		if connType == connections.Publish {
			action = "publish"
		}
		res, err := s.atomAuth.CheckAuthz(ctx, atom.AuthzRequest{
			SubjectID:  req.Msg.GetExternalId(),
			Action:     action,
			ResourceID: channelID,
			ObjectKind: "resource",
			ObjectID:   channelID,
			Context: map[string]any{
				"workspace_id": workspaceID,
				"device_type":  policies.DeviceType,
				"connection":   connType.String(),
				"topic_type":   uint32(topicType),
			},
		})
		if err != nil {
			if shouldDenyAuthorize(err) {
				return connect.NewResponse(&authv1.AuthzRes{Authorized: false}), nil
			}
			return nil, encodeError(err)
		}
		return connect.NewResponse(&authv1.AuthzRes{Authorized: res.Allowed}), nil
	}

	ar := &grpcChannelsV1.AuthzReq{
		Type:        uint32(connType),
		DeviceId:    req.Msg.GetExternalId(),
		DeviceType:  policies.DeviceType,
		ChannelId:   channelID,
		WorkspaceId: workspaceID,
	}
	res, err := s.channels.Authorize(ctx, ar)
	if err != nil {
		if shouldDenyAuthorize(err) {
			return connect.NewResponse(&authv1.AuthzRes{Authorized: false}), nil
		}
		return nil, encodeError(err)
	}

	return connect.NewResponse(&authv1.AuthzRes{Authorized: res.GetAuthorized()}), nil
}

// subscribeFilter returns the filter a subscription is authorized by. Only an
// MQTT shared subscription is unwrapped, once, to the filter inside
// "$share/<group>/". Other protocols, and brokers too old to send one, pass
// literal names: a "$share/" prefix there is part of the name, and unwrapping
// it would authorize a different resource from the one the broker opens.
func subscribeFilter(req *authv1.AuthzReq) (string, error) {
	if req.GetProtocol() != authv1.Protocol_PROTOCOL_MQTT {
		return req.GetTopic(), nil
	}
	_, filter, err := messaging.SplitSharedFilter(req.GetTopic())
	return filter, err
}

func shouldTryWorkspaceAuth(msg *authv1.AuthnReq, username, password string) bool {
	if username == "" || password == "" {
		return false
	}

	return strings.HasPrefix(msg.GetClientId(), "http:")
}

func shouldDenyAuthorize(err error) bool {
	if err == nil {
		return false
	}

	switch {
	case errors.Contains(err, svcerr.ErrAuthorization),
		errors.Contains(err, svcerr.ErrNotFound),
		errors.Contains(err, errors.ErrMalformedEntity),
		errors.Contains(err, messaging.ErrMalformedTopic),
		err == apiutil.ErrMissingID:
		return true
	}

	// Backward compatibility for gRPC client layers that may return
	// Internal with a payload containing "entity not found".
	return strings.Contains(err.Error(), svcerr.ErrNotFound.Error())
}

func encodeError(err error) error {
	switch {
	case errors.Contains(err, nil):
		return nil
	case errors.Contains(err, errors.ErrMalformedEntity),
		err == apiutil.ErrMissingID:
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Contains(err, svcerr.ErrAuthentication),
		strings.Contains(err.Error(), "use of expired key"):
		return connect.NewError(connect.CodeUnauthenticated, err)
	case errors.Contains(err, svcerr.ErrAuthorization):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Contains(err, messaging.ErrMalformedTopic):
		return connect.NewError(connect.CodeInvalidArgument, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
