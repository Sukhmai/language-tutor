package api

import (
	"context"
	"errors"
	"slices"

	"connectrpc.com/connect"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	coursev1 "github.com/sukhmai/language-tutor/internal/gen/course/v1"
	"github.com/sukhmai/language-tutor/internal/gen/course/v1/coursev1connect"
	"github.com/sukhmai/language-tutor/internal/languages"
)

// CourseHandler serves the learner's native language. Mounted behind the
// required auth interceptor -- every RPC acts on the authenticated caller.
type CourseHandler struct {
	db        *db.Queries
	analytics *analytics.Client
}

var _ coursev1connect.CourseServiceHandler = (*CourseHandler)(nil)

func (h *CourseHandler) GetNativeLanguage(ctx context.Context, _ *connect.Request[coursev1.GetNativeLanguageRequest]) (*connect.Response[coursev1.GetNativeLanguageResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	native, err := h.db.GetNativeLanguage(ctx, userID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&coursev1.GetNativeLanguageResponse{NativeLanguage: native}), nil
}

func (h *CourseHandler) SetNativeLanguage(ctx context.Context, req *connect.Request[coursev1.SetNativeLanguageRequest]) (*connect.Response[coursev1.SetNativeLanguageResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(languages.Codes(), req.Msg.NativeLanguage) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported native language"))
	}
	native, err := h.db.SetNativeLanguage(ctx, db.SetNativeLanguageParams{ID: userID, NativeLanguage: req.Msg.NativeLanguage})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "native language set", map[string]any{"native_language": native})
	return connect.NewResponse(&coursev1.SetNativeLanguageResponse{NativeLanguage: native}), nil
}
