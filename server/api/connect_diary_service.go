package api

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/emptypb"

	apipb "github.com/usememos/memos/proto/gen/api"
)

func (s *ConnectServiceHandler) GetDiaryStatus(ctx context.Context, req *connect.Request[apipb.GetDiaryStatusRequest]) (*connect.Response[apipb.GetDiaryStatusResponse], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*apipb.GetDiaryStatusResponse, error) {
		return s.APIService.GetDiaryStatus(ctx, req.Msg)
	})
}

func (s *ConnectServiceHandler) VerifyDiaryPassword(ctx context.Context, req *connect.Request[apipb.VerifyDiaryPasswordRequest]) (*connect.Response[emptypb.Empty], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*emptypb.Empty, error) {
		return s.APIService.VerifyDiaryPassword(ctx, req.Msg)
	})
}

func (s *ConnectServiceHandler) LockDiary(ctx context.Context, req *connect.Request[apipb.LockDiaryRequest]) (*connect.Response[emptypb.Empty], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*emptypb.Empty, error) {
		return s.APIService.LockDiary(ctx, req.Msg)
	})
}

func (s *ConnectServiceHandler) ListDiaryMemos(ctx context.Context, req *connect.Request[apipb.ListDiaryMemosRequest]) (*connect.Response[apipb.ListDiaryMemosResponse], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*apipb.ListDiaryMemosResponse, error) {
		return s.APIService.ListDiaryMemos(ctx, req.Msg)
	})
}

func (s *ConnectServiceHandler) SetDiaryPassword(ctx context.Context, req *connect.Request[apipb.SetDiaryPasswordRequest]) (*connect.Response[emptypb.Empty], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*emptypb.Empty, error) {
		return s.APIService.SetDiaryPassword(ctx, req.Msg)
	})
}

func (s *ConnectServiceHandler) ResetDiaryPassword(ctx context.Context, req *connect.Request[apipb.ResetDiaryPasswordRequest]) (*connect.Response[emptypb.Empty], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*emptypb.Empty, error) {
		return s.APIService.ResetDiaryPassword(ctx, req.Msg)
	})
}

func (s *ConnectServiceHandler) DisableDiary(ctx context.Context, req *connect.Request[apipb.DisableDiaryRequest]) (*connect.Response[emptypb.Empty], error) {
	return connectWithHeaderCarrier(ctx, func(ctx context.Context) (*emptypb.Empty, error) {
		return s.APIService.DisableDiary(ctx, req.Msg)
	})
}
