// Copyright (c) Abstract Machines
// SPDX-License-Identifier: Apache-2.0

package timescale

import (
	"encoding/json"
	"fmt"
	"strings"

	api "github.com/absmach/magistrala/api/http"
	"github.com/absmach/magistrala/pkg/errors"
	"github.com/absmach/magistrala/pkg/transformers/senml"
	"github.com/absmach/magistrala/readers"
	"github.com/absmach/magistrala/readers/pgutil"
	"github.com/jackc/pgerrcode"
	"github.com/jmoiron/sqlx" // required for DB access
	"github.com/lib/pq"
)

// Table for SenML messages.
const (
	defTable       = "messages"
	orderByTime    = "time"
	orderByCreated = "created"
)

var _ readers.MessageRepository = (*timescaleRepository)(nil)

const (
	messageFieldChannel      = "channel"
	messageFieldDeviceID     = "device_id"
	messageFieldDeviceIDs    = "device_ids"
	messageFieldScope        = "device_scope"
	scopeParamPublishers     = "scope_publishers"
	scopeParamSelfPublishers = "scope_self_publishers"
	scopeParamDeviceIDs      = "scope_device_ids"
	messageFieldName         = "name"
	messageFieldProtocol     = "protocol"
	messageFieldPublisher    = "publisher"
	messageFieldPublishers   = "publishers"
	messageFieldSubtopic     = "subtopic"
	messageFieldValue        = "value"
)

type timescaleRepository struct {
	db *sqlx.DB
}

// New returns new TimescaleSQL writer.
func New(db *sqlx.DB) readers.MessageRepository {
	return &timescaleRepository{
		db: db,
	}
}

func (tr timescaleRepository) ReadAll(chanID string, rpm readers.PageMetadata) (readers.MessagesPage, error) {
	format := defTable

	// Postgres folds an unquoted identifier to lower case, and that is
	// exactly how the writer creates a JSON format's table (its CREATE
	// TABLE IF NOT EXISTS %s is unquoted too). Quoting format below makes
	// it match-exact rather than fold, so it has to be lower-cased before
	// anything compares it against defTable, not after (P4) -- otherwise a
	// request for the default table spelled in another case (e.g. MESSAGES)
	// is judged "not the default", picks the JSON code path this table does
	// not fit, and only then normalizes down to defTable.
	if rpm.Format != "" {
		normalized := strings.ToLower(rpm.Format)
		if normalized != defTable {
			format = normalized
		}
	}

	isSenml := (format == defTable)

	// If aggregation is provided, add time_bucket and aggregation to the query
	const timeDivisor = 1000000000
	isAggregated := isSenml && rpm.Aggregation != "" && rpm.Interval != ""

	if rpm.Order == "" {
		switch {
		case isSenml:
			rpm.Order = orderByTime
		default:
			rpm.Order = orderByCreated
		}
	}

	orderClause := applyOrdering(rpm, isAggregated, isSenml)

	pgData := ""
	if rpm.Limit != 0 {
		pgData = "LIMIT :limit"
	}
	if rpm.Offset != 0 {
		if pgData != "" {
			pgData += " "
		}
		pgData += "OFFSET :offset"
	}

	timeColumn := orderByTime
	if !isSenml {
		timeColumn = orderByCreated
	}
	where := fmtCondition(rpm, timeColumn)

	// format is a request-supplied table name (readers/api/http/requests.go
	// restricts it to a bare identifier, but that check lives in a different
	// package and this call site must not rely on a caller having applied
	// it). Quoting it is what actually stops it from being interpreted as
	// anything other than one identifier -- an unquoted %s would let it close
	// the FROM clause and append arbitrary SQL that every WHERE predicate
	// MG-08's authorization relies on sits downstream of.
	quotedFormat := pq.QuoteIdentifier(format)

	var q string
	totalQuery := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s;`, quotedFormat, where)

	if isAggregated {
		q = fmt.Sprintf(`
			SELECT
				EXTRACT(epoch FROM time_bucket('%s', to_timestamp(time/%d))) *%d AS time,
				%s(value) AS value,
				FIRST(publisher, time) AS publisher,
				%s,
				FIRST(protocol, time) AS protocol,
				FIRST(subtopic, time) AS subtopic,
				FIRST(name,time) AS name,
				FIRST(unit, time) AS unit
			FROM
				%s
			WHERE
				%s
			GROUP BY 1
			%s
			%s;
			`,
			rpm.Interval, timeDivisor, timeDivisor, rpm.Aggregation, "FIRST(device_id, time) AS device_id", quotedFormat, where, orderClause, pgData)

		totalQuery = fmt.Sprintf(`SELECT COUNT(*) FROM (SELECT EXTRACT(epoch FROM time_bucket('%s', to_timestamp(time/%d))) AS time, %s(value) AS value FROM %s WHERE %s GROUP BY 1) AS subquery;`, rpm.Interval, timeDivisor, rpm.Aggregation, quotedFormat, where)
	} else {
		q = fmt.Sprintf(`SELECT * FROM %s WHERE %s %s %s;`, quotedFormat, where, orderClause, pgData)
	}

	params := map[string]any{
		messageFieldChannel:      chanID,
		"limit":                  rpm.Limit,
		"offset":                 rpm.Offset,
		messageFieldSubtopic:     rpm.Subtopic,
		messageFieldPublisher:    rpm.Publisher,
		messageFieldPublishers:   rpm.Publishers,
		messageFieldDeviceIDs:    rpm.DeviceIDs,
		scopeParamPublishers:     rpm.DeviceScope.Publishers(),
		scopeParamSelfPublishers: rpm.DeviceScope.SelfPublishers(),
		scopeParamDeviceIDs:      rpm.DeviceScope.Devices(),
		messageFieldName:         rpm.Name,
		messageFieldProtocol:     rpm.Protocol,
		messageFieldValue:        rpm.Value,
		"bool_value":             rpm.BoolValue,
		"string_value":           rpm.StringValue,
		"data_value":             rpm.DataValue,
		"from":                   rpm.From,
		"to":                     rpm.To,
	}

	rows, err := tr.db.NamedQuery(q, params)
	if err != nil {
		if pgErr, ok := pgutil.PgError(err); ok {
			switch pgErr.Code {
			case pgerrcode.UndefinedTable:
				return readers.MessagesPage{}, nil
			case pgerrcode.UndefinedColumn:
				if pgutil.IsLegacyJSONDeviceFilter(format, defTable, rpm, pgErr) {
					return pgutil.EmptyPage(rpm), nil
				}
			}
		}
		return readers.MessagesPage{}, errors.Wrap(readers.ErrReadMessages, err)
	}
	defer rows.Close()

	page := pgutil.EmptyPage(rpm)

	switch format {
	case defTable:
		for rows.Next() {
			msg := senmlMessage{Message: senml.Message{}}
			if err := rows.StructScan(&msg); err != nil {
				return readers.MessagesPage{}, errors.Wrap(readers.ErrReadMessages, err)
			}

			page.Messages = append(page.Messages, msg.Message)
		}
	default:
		for rows.Next() {
			msg := jsonMessage{}
			if err := rows.StructScan(&msg); err != nil {
				return readers.MessagesPage{}, errors.Wrap(readers.ErrReadMessages, err)
			}
			m, err := msg.toMap()
			if err != nil {
				return readers.MessagesPage{}, errors.Wrap(readers.ErrReadMessages, err)
			}
			page.Messages = append(page.Messages, m)
		}
	}

	rows, err = tr.db.NamedQuery(totalQuery, params)
	if err != nil {
		if pgErr, ok := pgutil.PgError(err); ok {
			if pgErr.Code == pgerrcode.UndefinedColumn && pgutil.IsLegacyJSONDeviceFilter(format, defTable, rpm, pgErr) {
				return pgutil.EmptyPage(rpm), nil
			}
		}
		return readers.MessagesPage{}, errors.Wrap(readers.ErrReadMessages, err)
	}
	defer rows.Close()

	total := uint64(0)
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return page, err
		}
	}
	page.Total = total

	return page, nil
}

// ListGatewayDevices implements readers.MessageRepository. The WHERE clause
// pgutil.DeviceStats builds leads with channel then publisher, matching this
// backend's idx_channel_publisher_device_id_time, so this direction does not
// fall back to a full partition scan.
func (tr timescaleRepository) ListGatewayDevices(chanID, publisherID string, rpm readers.PageMetadata) (readers.DeviceStatsPage, error) {
	return pgutil.DeviceStats(tr.db, defTable, chanID, messageFieldPublisher, publisherID, messageFieldDeviceID, true, rpm)
}

// ListDeviceGateways implements readers.MessageRepository. The WHERE clause
// pgutil.DeviceStats builds leads with channel then device_id, matching the
// leading columns of MG-06's idx_channel_device_id_name_time, so this
// direction does not fall back to a full partition scan either.
func (tr timescaleRepository) ListDeviceGateways(chanID, deviceID string, rpm readers.PageMetadata) (readers.DeviceStatsPage, error) {
	return pgutil.DeviceStats(tr.db, defTable, chanID, messageFieldDeviceID, deviceID, messageFieldPublisher, false, rpm)
}

// matchNothing is the WHERE clause when the filters cannot be read. The
// caller's DeviceScope is one of them, so leaving them out would show more than
// the caller may see.
const matchNothing = `FALSE`

// fmtCondition builds the WHERE clause. timeColumn is the column the from/to
// bounds apply to: "time" for SenML and "created" for a JSON format, whose
// table has no "time" column.
func fmtCondition(rpm readers.PageMetadata, timeColumn string) string {
	// Indexed columns conditions based on indices order.
	chCondition := " channel = :channel "

	var query map[string]any
	meta, err := json.Marshal(rpm)
	if err != nil {
		return matchNothing
	}
	if err := json.Unmarshal(meta, &query); err != nil {
		return matchNothing
	}

	conditions := []string{chCondition}

	if _, ok := query[messageFieldSubtopic]; ok {
		conditions = append(conditions, " subtopic = :subtopic ")
	}

	if _, ok := query[messageFieldPublishers]; ok {
		conditions = append(conditions, " publisher = ANY(:publishers) ")
	} else if _, ok := query[messageFieldPublisher]; ok {
		conditions = append(conditions, " publisher = :publisher ")
	}

	// The authorization scope is an OR of three legs, not AND — see the
	// matching comment in readers/postgres/messages.go's fmtCondition for the
	// full reasoning behind each. In short: leg 1 trusts a non-gateway held
	// device's publisher identity unconditionally, since it is never anyone's
	// relay (R1); leg 2 is the previous device_id = '' guard, kept for a
	// held device flagged as a gateway (spec §8 A12) publishing its own
	// telemetry; leg 3 is the unchanged device_id-based relay match.
	if _, ok := query[messageFieldScope]; ok {
		conditions = append(conditions, " ( publisher = ANY(:scope_self_publishers) OR (device_id = '' AND publisher = ANY(:scope_publishers)) OR device_id = ANY(:scope_device_ids) ) ")
	}

	// Ordered to match idx_channel_device_id_name_time, which sits between the
	// publisher and name indexes.
	if _, ok := query[messageFieldDeviceIDs]; ok {
		conditions = append(conditions, " device_id = ANY(:device_ids) ")
	}

	if _, ok := query[messageFieldName]; ok {
		conditions = append(conditions, " name = :name ")
	}

	if _, ok := query["from"]; ok {
		conditions = append(conditions, fmt.Sprintf(" %s >= :from ", timeColumn))
	}

	if _, ok := query["to"]; ok {
		conditions = append(conditions, fmt.Sprintf(" %s < :to ", timeColumn))
	}

	// Non Indexed columns conditions added after indexed columns conditions order.
	if _, ok := query[messageFieldProtocol]; ok {
		conditions = append(conditions, " protocol = :protocol ")
	}

	for name := range query {
		switch name {
		case "v":
			comparator := readers.ParseValueComparator(query)
			conditions = append(conditions, fmt.Sprintf(" value %s :value ", comparator))
		case "vb":
			conditions = append(conditions, "bool_value = :bool_value")
		case "vs":
			comparator := readers.ParseValueComparator(query)
			switch comparator {
			case "=":
				conditions = append(conditions, " string_value = :string_value ")
			case ">":
				conditions = append(conditions, " string_value LIKE '%%' || :string_value || '%%' AND string_value <> :string_value ")
			case ">=":
				conditions = append(conditions, " string_value LIKE '%%' || :string_value || '%%' ")
			case "<=":
				conditions = append(conditions, " :string_value LIKE '%%' || string_value || '%%' ")
			case "<":
				conditions = append(conditions, " :string_value LIKE '%%' || string_value || '%%' AND string_value <> :string_value ")
			}
		case "vd":
			comparator := readers.ParseValueComparator(query)
			conditions = append(conditions, fmt.Sprintf(" data_value %s :data_value ", comparator))
		}
	}

	return strings.Join(conditions, " AND ")
}

type senmlMessage struct {
	ID string `db:"id"`
	senml.Message
}

type jsonMessage struct {
	Channel   string `db:"channel"`
	Created   int64  `db:"created"`
	Subtopic  string `db:"subtopic"`
	Publisher string `db:"publisher"`
	Protocol  string `db:"protocol"`
	Payload   []byte `db:"payload"`
	DeviceID  string `db:"device_id"`
}

func (msg jsonMessage) toMap() (map[string]any, error) {
	ret := map[string]any{
		messageFieldChannel:   msg.Channel,
		"created":             msg.Created,
		messageFieldSubtopic:  msg.Subtopic,
		messageFieldPublisher: msg.Publisher,
		messageFieldProtocol:  msg.Protocol,
		"payload":             map[string]any{},
	}
	// Mirrors the `omitempty` on senml.Message.DeviceId: rows with no device —
	// direct publishers, or anything written before this column existed — are
	// reported exactly as they were before.
	if msg.DeviceID != "" {
		ret[messageFieldDeviceID] = msg.DeviceID
	}
	pld := make(map[string]any)
	if err := json.Unmarshal(msg.Payload, &pld); err != nil {
		return nil, err
	}
	ret["payload"] = pld
	return ret, nil
}

func applyOrdering(pm readers.PageMetadata, isAggregated bool, isSenml bool) string {
	timeCol := orderByTime
	if !isSenml {
		timeCol = orderByCreated
	}

	dir := pm.Dir
	if dir != api.AscDir && dir != api.DescDir {
		dir = api.DescDir
	}

	aggCols := map[string]bool{
		orderByTime:           true,
		messageFieldValue:     true,
		"sum":                 true,
		messageFieldPublisher: true,
		messageFieldProtocol:  true,
		messageFieldSubtopic:  true,
		messageFieldName:      true,
		"unit":                true,
	}

	senmlCols := map[string]bool{
		orderByTime:           true,
		messageFieldValue:     true,
		"bool_value":          true,
		"string_value":        true,
		"data_value":          true,
		messageFieldPublisher: true,
		messageFieldName:      true,
		messageFieldProtocol:  true,
		messageFieldChannel:   true,
		messageFieldSubtopic:  true,
		"unit":                true,
	}

	jsonCols := map[string]bool{
		orderByCreated: true, messageFieldPublisher: true, messageFieldProtocol: true,
		messageFieldChannel: true, messageFieldSubtopic: true,
	}

	if isAggregated {
		col := pm.Order
		if !aggCols[col] {
			col = orderByTime
		}
		if col == orderByTime {
			return fmt.Sprintf("ORDER BY time %s", dir)
		}
		return fmt.Sprintf("ORDER BY %s %s, time %s", col, dir, dir)
	}

	col := pm.Order
	switch {
	case isSenml:
		if !senmlCols[col] {
			col = orderByTime
		}
	case !isSenml:
		if !jsonCols[col] {
			col = orderByCreated
		}
	}

	secondary := fmt.Sprintf("%s DESC", timeCol)

	if col == timeCol {
		return fmt.Sprintf("ORDER BY %s %s", col, dir)
	}
	return fmt.Sprintf("ORDER BY %s %s, %s", col, dir, secondary)
}
