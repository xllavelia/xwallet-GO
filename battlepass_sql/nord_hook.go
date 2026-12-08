package battlepass_sql

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// NordGrantHook lets the Battle Pass grant NORD components without importing
// nord_sql (which itself imports this package for quest metrics). nord_sql
// registers the implementation in its init().
var NordGrantHook func(ctx context.Context, tx pgx.Tx, userID int, componentID string) error

var ErrNordGrantUnavailable = errors.New("nord reward is not available")
