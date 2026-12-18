package auth

import (
	"context"

	a "github.com/sahilleth/Payzappgo/api/gen/go/payzappgo/auth/v1"
	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type RPC struct {
	a.UnimplementedAuthServiceServer
	Service *Service
}

func profile(p Profile, err error) (*a.Profile, error) {
	if err != nil {
		return nil, err
	}
	ts := timestamppb.New(p.Created)
	if err := ts.CheckValid(); err != nil {
		return nil, err
	}
	return &a.Profile{Id: p.ID.String(), Email: p.Email, CreatedAt: ts}, nil
}
func credentials(t Tokens) *a.Credentials {
	return &a.Credentials{AccessToken: t.Access, RefreshToken: t.Refresh, ExpiresIn: t.Expires, TokenType: t.Type}
}
func (s *RPC) Register(ctx context.Context, r *a.RegisterRequest) (*a.RegisterResponse, error) {
	p, e := profile(s.Service.Register(ctx, r.Email, r.Password))
	return &a.RegisterResponse{Profile: p}, e
}
func (s *RPC) Login(ctx context.Context, r *a.LoginRequest) (*a.LoginResponse, error) {
	t, e := s.Service.Login(ctx, r.Email, r.Password)
	return &a.LoginResponse{Credentials: credentials(t)}, e
}
func (s *RPC) Refresh(ctx context.Context, r *a.RefreshRequest) (*a.RefreshResponse, error) {
	t, e := s.Service.Refresh(ctx, r.RefreshToken)
	return &a.RefreshResponse{Credentials: credentials(t)}, e
}
func (s *RPC) GetMe(ctx context.Context, _ *a.GetMeRequest) (*a.GetMeResponse, error) {
	p, _ := authn.From(ctx)
	u, e := profile(s.Service.Me(ctx, p))
	return &a.GetMeResponse{Profile: u}, e
}
func (s *RPC) Logout(ctx context.Context, _ *a.LogoutRequest) (*a.LogoutResponse, error) {
	p, _ := authn.From(ctx)
	return &a.LogoutResponse{}, s.Service.Logout(ctx, p, false)
}
func (s *RPC) LogoutAll(ctx context.Context, _ *a.LogoutAllRequest) (*a.LogoutAllResponse, error) {
	p, _ := authn.From(ctx)
	return &a.LogoutAllResponse{}, s.Service.Logout(ctx, p, true)
}
