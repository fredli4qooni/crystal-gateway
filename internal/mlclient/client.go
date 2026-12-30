package mlclient

import (
	"context"
	"errors"
	"sync"
	"time"

	pb "crystal-gateway/gen/creditriskpb"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

var ErrCircuitOpen = errors.New("layanan ML sementara tidak tersedia (circuit breaker terbuka)")

type CBState int

const (
	StateClosed CBState = iota
	StateOpen
	StateHalfOpen
)

func (s CBState) String() string {
	switch s {
	case StateClosed:
		return "CLOSED"
	case StateOpen:
		return "OPEN"
	case StateHalfOpen:
		return "HALF_OPEN"
	default:
		return "UNKNOWN"
	}
}

type CircuitBreaker struct {
	mu               sync.Mutex
	state            CBState
	failures         int
	failureThreshold int
	resetTimeout     time.Duration
	lastFailureAt    time.Time
	halfOpenInFlight bool
	nowFn            func() time.Time
}

func NewCircuitBreaker(failureThreshold int, resetTimeout time.Duration) *CircuitBreaker {
	if failureThreshold <= 0 {
		failureThreshold = 5
	}
	if resetTimeout <= 0 {
		resetTimeout = 15 * time.Second
	}
	return &CircuitBreaker{
		state:            StateClosed,
		failureThreshold: failureThreshold,
		resetTimeout:     resetTimeout,
		nowFn:            time.Now,
	}
}

func (cb *CircuitBreaker) State() CBState {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.state
}

func (cb *CircuitBreaker) Allow() error {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	switch cb.state {
	case StateClosed:
		return nil
	case StateOpen:
		if cb.nowFn().Sub(cb.lastFailureAt) >= cb.resetTimeout {
			cb.state = StateHalfOpen
			cb.halfOpenInFlight = true
			return nil
		}
		return ErrCircuitOpen
	case StateHalfOpen:
		if cb.halfOpenInFlight {
			return ErrCircuitOpen
		}
		cb.halfOpenInFlight = true
		return nil
	default:
		return nil
	}
}

func (cb *CircuitBreaker) RecordResult(err error) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if err == nil || !isTransportFailure(err) {
		cb.failures = 0
		cb.halfOpenInFlight = false
		cb.state = StateClosed
		return
	}

	cb.failures++
	cb.lastFailureAt = cb.nowFn()
	if cb.state == StateHalfOpen {
		cb.halfOpenInFlight = false
		cb.state = StateOpen
		return
	}
	if cb.failures >= cb.failureThreshold {
		cb.state = StateOpen
	}
}

func isTransportFailure(err error) bool {
	if err == nil {
		return false
	}
	st, ok := status.FromError(err)
	if !ok {
		return true
	}
	return st.Code() == codes.Unavailable || st.Code() == codes.DeadlineExceeded || st.Code() == codes.ResourceExhausted
}

type Client interface {
	Health(ctx context.Context) (*pb.HealthResponse, error)
	Score(ctx context.Context, req *pb.ScoreRequest) (*pb.ScoreResponse, error)
	BatchScore(ctx context.Context, req *pb.BatchScoreRequest) (*pb.BatchScoreResponse, error)
	GetModelCard(ctx context.Context, req *pb.ModelCardRequest) (*pb.ModelCardResponse, error)
	GetFairnessAudit(ctx context.Context, req *pb.FairnessAuditRequest) (*pb.FairnessAuditResponse, error)
	AnalyzeDrift(ctx context.Context, req *pb.DriftRequest) (*pb.DriftResponse, error)
	TriggerRetrain(ctx context.Context, req *pb.RetrainRequest) (*pb.RetrainResponse, error)
	GetRetrainStatus(ctx context.Context, req *pb.RetrainStatusRequest) (*pb.RetrainStatusResponse, error)
	PromoteModel(ctx context.Context, req *pb.PromoteRequest) (*pb.PromoteResponse, error)
	RollbackModel(ctx context.Context, req *pb.RollbackRequest) (*pb.RollbackResponse, error)
	CircuitState() string
	Close() error
}

type GRPCClient struct {
	conn *grpc.ClientConn
	stub pb.CreditRiskServiceClient
	cb   *CircuitBreaker
}

func NewGRPCClient(addr string) (*GRPCClient, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &GRPCClient{
		conn: conn,
		stub: pb.NewCreditRiskServiceClient(conn),
		cb:   NewCircuitBreaker(5, 15*time.Second),
	}, nil
}

func (c *GRPCClient) CircuitState() string {
	return c.cb.State().String()
}

func (c *GRPCClient) Close() error {
	return c.conn.Close()
}

func callWithCB[T any](ctx context.Context, cb *CircuitBreaker, timeout time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := cb.Allow(); err != nil {
		return zero, err
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := fn(cctx)
	cb.RecordResult(err)
	return resp, err
}

func (c *GRPCClient) Health(ctx context.Context) (*pb.HealthResponse, error) {
	return callWithCB(ctx, c.cb, 3*time.Second, func(cctx context.Context) (*pb.HealthResponse, error) {
		return c.stub.Health(cctx, &pb.HealthRequest{})
	})
}

func (c *GRPCClient) Score(ctx context.Context, req *pb.ScoreRequest) (*pb.ScoreResponse, error) {
	return callWithCB(ctx, c.cb, 5*time.Second, func(cctx context.Context) (*pb.ScoreResponse, error) {
		return c.stub.Score(cctx, req)
	})
}

func (c *GRPCClient) BatchScore(ctx context.Context, req *pb.BatchScoreRequest) (*pb.BatchScoreResponse, error) {
	return callWithCB(ctx, c.cb, 20*time.Second, func(cctx context.Context) (*pb.BatchScoreResponse, error) {
		return c.stub.BatchScore(cctx, req)
	})
}

func (c *GRPCClient) GetModelCard(ctx context.Context, req *pb.ModelCardRequest) (*pb.ModelCardResponse, error) {
	return callWithCB(ctx, c.cb, 10*time.Second, func(cctx context.Context) (*pb.ModelCardResponse, error) {
		return c.stub.GetModelCard(cctx, req)
	})
}

func (c *GRPCClient) GetFairnessAudit(ctx context.Context, req *pb.FairnessAuditRequest) (*pb.FairnessAuditResponse, error) {
	return callWithCB(ctx, c.cb, 20*time.Second, func(cctx context.Context) (*pb.FairnessAuditResponse, error) {
		return c.stub.GetFairnessAudit(cctx, req)
	})
}

func (c *GRPCClient) AnalyzeDrift(ctx context.Context, req *pb.DriftRequest) (*pb.DriftResponse, error) {
	return callWithCB(ctx, c.cb, 20*time.Second, func(cctx context.Context) (*pb.DriftResponse, error) {
		return c.stub.AnalyzeDrift(cctx, req)
	})
}

func (c *GRPCClient) TriggerRetrain(ctx context.Context, req *pb.RetrainRequest) (*pb.RetrainResponse, error) {
	return callWithCB(ctx, c.cb, 10*time.Second, func(cctx context.Context) (*pb.RetrainResponse, error) {
		return c.stub.TriggerRetrain(cctx, req)
	})
}

func (c *GRPCClient) GetRetrainStatus(ctx context.Context, req *pb.RetrainStatusRequest) (*pb.RetrainStatusResponse, error) {
	return callWithCB(ctx, c.cb, 10*time.Second, func(cctx context.Context) (*pb.RetrainStatusResponse, error) {
		return c.stub.GetRetrainStatus(cctx, req)
	})
}

func (c *GRPCClient) PromoteModel(ctx context.Context, req *pb.PromoteRequest) (*pb.PromoteResponse, error) {
	return callWithCB(ctx, c.cb, 15*time.Second, func(cctx context.Context) (*pb.PromoteResponse, error) {
		return c.stub.PromoteModel(cctx, req)
	})
}

func (c *GRPCClient) RollbackModel(ctx context.Context, req *pb.RollbackRequest) (*pb.RollbackResponse, error) {
	return callWithCB(ctx, c.cb, 10*time.Second, func(cctx context.Context) (*pb.RollbackResponse, error) {
		return c.stub.RollbackModel(cctx, req)
	})
}
