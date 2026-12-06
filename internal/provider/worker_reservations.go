package provider

import (
	"context"
	"errors"
	"sync"
)

type sessionReservation struct {
	authorization ExecutionAuthorization
	started       bool
}

type workerReservations struct {
	businessMu   sync.Mutex
	reservations map[string]sessionReservation
	stats        RuntimeStats
}

func (r *workerReservations) Stats() RuntimeStats {
	r.businessMu.Lock()
	defer r.businessMu.Unlock()
	return r.stats
}

func (r *workerReservations) reserve(ctx context.Context, authorization ExecutionAuthorization, mode string, profile ExecutionProfile, surface ToolSurface) (Reservation, error) {
	r.businessMu.Lock()
	defer r.businessMu.Unlock()
	if _, exists := r.reservations[authorization.SessionID]; exists {
		return Reservation{}, errBusinessReservationAlreadyUsed
	}
	if err := ctx.Err(); err != nil {
		return Reservation{}, err
	}
	if err := validateRuntimeBinding(authorization, mode, profile, surface); err != nil {
		return Reservation{}, err
	}
	reservation := Reservation{ID: authorization.SessionID}
	if r.reservations == nil {
		r.reservations = make(map[string]sessionReservation)
	}
	r.reservations[reservation.ID] = sessionReservation{authorization: authorization}
	r.stats.Reservations++
	r.stats.ActiveReservations++
	return reservation, nil
}

func (r *workerReservations) CloseReservation(ctx context.Context, reservation Reservation, reason string) error {
	if reason == "" {
		return errors.New("reservation close reason is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.businessMu.Lock()
	defer r.businessMu.Unlock()
	if _, exists := r.reservations[reservation.ID]; !exists {
		return nil
	}
	delete(r.reservations, reservation.ID)
	if r.stats.ActiveReservations > 0 {
		r.stats.ActiveReservations--
	}
	r.stats.ClosedReservations++
	return nil
}

func (r *workerReservations) consumeBusinessStartReservation(options SessionStartOptions) error {
	r.businessMu.Lock()
	defer r.businessMu.Unlock()
	reservation, exists := r.reservations[options.SessionID]
	if !exists {
		return errBusinessReservationRequired
	}
	if reservation.started {
		return errBusinessReservationAlreadyUsed
	}
	reservation.started = true
	r.reservations[options.SessionID] = reservation
	authorization := reservation.authorization
	if options.SessionID != authorization.SessionID || options.Model != authorization.Model || options.Effort != authorization.Effort || options.Profile != authorization.Profile || options.MissionID != authorization.MissionID || options.TaskID != authorization.TaskID || options.ToolSurface.ManifestDigest != authorization.ToolSurfaceDigest || options.ToolSurface.ToolCount != authorization.ToolCount || options.ToolSurface.AggregateSchemaBytes != authorization.AggregateSchemaBytes || options.ToolSurface.AggregateSchemaDigest != authorization.AggregateSchemaDigest {
		return errors.New("business provider Start does not match its one-use authorization reservation")
	}
	return nil
}
