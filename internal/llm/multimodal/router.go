package multimodal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

const MaxInlineBinaryPerTurn = 5

var (
	ErrProviderUnsupportedMedia = errors.New("ERR_PROVIDER_UNSUPPORTED_MEDIA: selected provider or model does not support this media type")
	ErrTooManyInlineImages      = errors.New("too many inline binary attachments (max 5 per turn)")
	ErrAttachmentTooLarge       = errors.New("attachment exceeds configured upload limit")
)

// PlanAttachment validates a file against provider/model capabilities and picks its IngestTransport.
func PlanAttachment(
	provider session.ProviderID,
	spec session.ModelSpec,
	prefs session.MediaPreferences,
	entry workspace.FileEntry,
	forcePureGoOffice bool,
) (session.AttachmentInput, error) {
	caps := ResolveCapabilities(spec)
	inlineLimit := int64(prefs.InlineThresholdMiB) * 1024 * 1024
	if inlineLimit <= 0 {
		inlineLimit = 15 * 1024 * 1024
	}
	uploadLimit := int64(prefs.MaxUploadMiB) * 1024 * 1024
	if uploadLimit <= 0 {
		uploadLimit = 200 * 1024 * 1024
	}

	var transport session.IngestTransport
	switch entry.Kind {
	case session.KindText:
		transport = session.TransportTextInline

	case session.KindImage:
		if !caps.SupportsVision {
			return session.AttachmentInput{}, fmt.Errorf("%w: vision is disabled on this model profile", ErrProviderUnsupportedMedia)
		}
		if entry.SizeBytes > inlineLimit {
			return session.AttachmentInput{}, fmt.Errorf("%w: image %s (%d bytes > %d)", ErrAttachmentTooLarge, entry.RelPath, entry.SizeBytes, inlineLimit)
		}
		transport = session.TransportBinaryInline

	case session.KindPDF:
		if !caps.SupportsPDF {
			return session.AttachmentInput{}, fmt.Errorf("%w: PDF is unsupported on this model profile", ErrProviderUnsupportedMedia)
		}
		if entry.SizeBytes <= inlineLimit {
			transport = session.TransportBinaryInline
		} else if provider == session.ProviderGemini {
			if entry.SizeBytes > uploadLimit {
				return session.AttachmentInput{}, fmt.Errorf("%w: PDF %s (%d bytes > %d)", ErrAttachmentTooLarge, entry.RelPath, entry.SizeBytes, uploadLimit)
			}
			transport = session.TransportGeminiFilesAPI
		} else {
			return session.AttachmentInput{}, fmt.Errorf("%w: PDF > %d MiB requires Gemini Files API", ErrAttachmentTooLarge, prefs.InlineThresholdMiB)
		}

	case session.KindOfficeDocx, session.KindOfficeXlsx:
		if entry.SizeBytes > MaxOfficeArchiveBytes {
			return session.AttachmentInput{}, fmt.Errorf("%w: office file %s exceeds %d bytes", ErrArchiveLimit, entry.RelPath, MaxOfficeArchiveBytes)
		}
		if !forcePureGoOffice && provider == session.ProviderGemini && prefs.EnableGeminiNativeOffice && entry.SizeBytes <= inlineLimit {
			transport = session.TransportBinaryInline
		} else {
			transport = session.TransportOfficeExtractedText
		}

	case session.KindAudio:
		if provider != session.ProviderGemini || !caps.SupportsAudio {
			return session.AttachmentInput{}, fmt.Errorf("%w: audio attachments require Gemini provider", ErrProviderUnsupportedMedia)
		}
		if entry.SizeBytes > uploadLimit {
			return session.AttachmentInput{}, fmt.Errorf("%w: audio %s exceeds %d bytes", ErrAttachmentTooLarge, entry.RelPath, uploadLimit)
		}
		transport = session.TransportGeminiFilesAPI

	case session.KindVideo:
		if provider != session.ProviderGemini || !caps.SupportsVideo {
			return session.AttachmentInput{}, fmt.Errorf("%w: video attachments require Gemini provider", ErrProviderUnsupportedMedia)
		}
		if entry.SizeBytes > uploadLimit {
			return session.AttachmentInput{}, fmt.Errorf("%w: video %s exceeds %d bytes", ErrAttachmentTooLarge, entry.RelPath, uploadLimit)
		}
		transport = session.TransportGeminiFilesAPI

	default:
		return session.AttachmentInput{}, fmt.Errorf("%w: unsupported attachment kind %q", ErrProviderUnsupportedMedia, entry.Kind)
	}

	return session.AttachmentInput{
		RelPath:   entry.RelPath,
		Kind:      entry.Kind,
		Transport: transport,
		MimeType:  entry.MimeType,
		SizeBytes: entry.SizeBytes,
	}, nil
}

// PrepareRequest configures one batch of user-selected attachments for an advisor turn.
type PrepareRequest struct {
	Workspace          *workspace.Workspace
	Provider           session.ProviderID
	BaseURL            string
	Model              session.ModelSpec
	MediaPrefs         session.MediaPreferences
	Vault              *secret.Vault
	FilesClient        *GeminiFilesClient
	RelPaths           []string
	ExistingRemoteRefs []session.RemoteFileRef
	ForcePureGoOffice  bool
	OnMediaStatus      MediaStatusFunc
}

// PrepareResult returns provider-ready parts, metadata, and newly uploaded RemoteFileRefs.
type PrepareResult struct {
	Parts           []llm.ContentPart
	Attachments     []session.AttachmentInput
	NewRemoteRefs   []session.RemoteFileRef
	EstimatedTokens int
}

// PrepareAttachments reads ONLY explicitly attached files via os.Root, extracts OOXML or uploads
// large/media files via Gemini Files API, and builds provider-neutral llm.ContentPart slices.
func PrepareAttachments(ctx context.Context, req PrepareRequest) (PrepareResult, error) {
	if req.Workspace == nil || len(req.RelPaths) == 0 {
		return PrepareResult{}, nil
	}

	var res PrepareResult
	inlineBinaryCount := 0
	seen := map[string]struct{}{}

	for _, rawRel := range req.RelPaths {
		entry, ok := req.Workspace.FindEntry(rawRel)
		if !ok {
			return res, fmt.Errorf("attachment %q not found in indexed workspace", rawRel)
		}
		if _, dup := seen[entry.RelPath]; dup {
			continue
		}
		seen[entry.RelPath] = struct{}{}

		att, err := PlanAttachment(req.Provider, req.Model, req.MediaPrefs, entry, req.ForcePureGoOffice)
		if err != nil {
			return res, err
		}

		switch att.Transport {
		case session.TransportTextInline:
			txt, err := req.Workspace.ReadFileLines(entry.RelPath, 1, workspace.MaxReadLines)
			if err != nil {
				return res, err
			}
			note := ""
			if txt.Truncated {
				note = fmt.Sprintf("\n[Note: truncated at L%d of %d; use read_file for further lines]", txt.EndLine, txt.TotalLines)
			}
			formatted := fmt.Sprintf("[Attached File: %s (L%d-L%d)]\n```\n%s```%s", txt.RelPath, txt.StartLine, txt.EndLine, txt.Content, note)
			res.Parts = append(res.Parts, llm.ContentPart{
				Kind:          llm.PartText,
				Text:          formatted,
				SourceRelPath: entry.RelPath,
			})
			res.EstimatedTokens += workspace.EstimateTokens(session.KindText, int64(len(formatted)), 0)

		case session.TransportOfficeExtractedText:
			rawBytes, _, kind, err := req.Workspace.ReadBoundedMedia(entry.RelPath, MaxOfficeArchiveBytes)
			if err != nil {
				return res, err
			}
			var extracted string
			if kind == session.KindOfficeDocx {
				extracted, err = ExtractDocx(rawBytes)
			} else {
				extracted, err = ExtractXlsx(rawBytes)
			}
			if err != nil {
				return res, err
			}
			formatted := fmt.Sprintf("[Attached Office Document (Extracted): %s]\n%s", entry.RelPath, extracted)
			res.Parts = append(res.Parts, llm.ContentPart{
				Kind:          llm.PartText,
				Text:          formatted,
				SourceRelPath: entry.RelPath,
			})
			res.EstimatedTokens += workspace.EstimateTokens(session.KindText, int64(len(formatted)), 0)

		case session.TransportBinaryInline:
			inlineBinaryCount++
			if inlineBinaryCount > MaxInlineBinaryPerTurn {
				return res, ErrTooManyInlineImages
			}
			limit := int64(req.MediaPrefs.InlineThresholdMiB) * 1024 * 1024
			if limit <= 0 {
				limit = 15 * 1024 * 1024
			}
			rawBytes, mime, _, err := req.Workspace.ReadBoundedMedia(entry.RelPath, limit)
			if err != nil {
				return res, err
			}
			att.MimeType = mime
			res.Parts = append(res.Parts, llm.ContentPart{
				Kind:          llm.PartInlineBinary,
				MimeType:      mime,
				Data:          rawBytes,
				SourceRelPath: entry.RelPath,
			})
			res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, int64(len(rawBytes)), 0)

		case session.TransportGeminiFilesAPI:
			if reused, ok := findReusableRemoteRef(req.ExistingRemoteRefs, entry.RelPath); ok {
				res.Parts = append(res.Parts, llm.ContentPart{
					Kind:          llm.PartFileURI,
					MimeType:      reused.MimeType,
					FileURI:       reused.FileURI,
					SourceRelPath: entry.RelPath,
				})
				res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, entry.SizeBytes, 0)
				break
			}
			if req.FilesClient == nil {
				return res, errors.New("GeminiFilesClient is not configured")
			}
			limit := int64(req.MediaPrefs.MaxUploadMiB) * 1024 * 1024
			if limit <= 0 {
				limit = 200 * 1024 * 1024
			}
			rawBytes, mime, _, err := req.Workspace.ReadBoundedMedia(entry.RelPath, limit)
			if err != nil {
				return res, err
			}
			ref, err := req.FilesClient.UploadAndAwaitActive(ctx, req.BaseURL, req.Vault, entry.RelPath, mime, rawBytes, req.OnMediaStatus)
			if err != nil {
				return res, err
			}
			att.MimeType = ref.MimeType
			res.NewRemoteRefs = append(res.NewRemoteRefs, ref)
			res.Parts = append(res.Parts, llm.ContentPart{
				Kind:          llm.PartFileURI,
				MimeType:      ref.MimeType,
				FileURI:       ref.FileURI,
				SourceRelPath: entry.RelPath,
			})
			res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, int64(len(rawBytes)), 0)
		}

		res.Attachments = append(res.Attachments, att)
	}

	return res, nil
}

func findReusableRemoteRef(refs []session.RemoteFileRef, relPath string) (session.RemoteFileRef, bool) {
	now := time.Now()
	for _, r := range refs {
		if !strings.EqualFold(r.LocalRelPath, relPath) || r.State != session.RemoteStateActive || r.FileURI == "" {
			continue
		}
		if exp, err := time.Parse(time.RFC3339, r.ExpiresAt); err == nil && now.Before(exp) {
			return r, true
		}
	}
	return session.RemoteFileRef{}, false
}
