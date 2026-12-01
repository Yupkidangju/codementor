package multimodal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
			if entry.SizeBytes > MaxPDFArchiveBytes {
				return session.AttachmentInput{}, fmt.Errorf("%w: PDF %s (%d bytes > %d)", ErrAttachmentTooLarge, entry.RelPath, entry.SizeBytes, MaxPDFArchiveBytes)
			}
			transport = session.TransportOfficeExtractedText
		} else if entry.SizeBytes <= inlineLimit {
			transport = session.TransportBinaryInline
		} else if provider == session.ProviderGemini {
			if entry.SizeBytes > uploadLimit {
				return session.AttachmentInput{}, fmt.Errorf("%w: PDF %s (%d bytes > %d)", ErrAttachmentTooLarge, entry.RelPath, entry.SizeBytes, uploadLimit)
			}
			transport = session.TransportGeminiFilesAPI
		} else {
			if entry.SizeBytes > MaxPDFArchiveBytes {
				return session.AttachmentInput{}, fmt.Errorf("%w: PDF %s (%d bytes > %d)", ErrAttachmentTooLarge, entry.RelPath, entry.SizeBytes, MaxPDFArchiveBytes)
			}
			transport = session.TransportOfficeExtractedText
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

	case session.KindOfficePptx, session.KindOfficeHwpx:
		if entry.SizeBytes > MaxOfficeArchiveBytes {
			return session.AttachmentInput{}, fmt.Errorf("%w: office file %s exceeds %d bytes", ErrArchiveLimit, entry.RelPath, MaxOfficeArchiveBytes)
		}
		transport = session.TransportOfficeExtractedText

	case session.KindNotebookIpynb:
		if entry.SizeBytes > MaxNotebookBytes {
			return session.AttachmentInput{}, fmt.Errorf("%w: notebook %s exceeds %d bytes", ErrArchiveLimit, entry.RelPath, MaxNotebookBytes)
		}
		transport = session.TransportOfficeExtractedText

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
	OnRemoteRefUpdate  RemoteRefUpdateFunc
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
	return prepareAttachments(ctx, req, false)
}

// EstimateAttachments runs the identical local attachment preparation pipeline as PrepareAttachments
// (300-line text truncation/formatting, Pure-Go OOXML extraction, binary/media token sizing) without
// performing any Gemini Files API network uploads (IMP-F005).
func EstimateAttachments(req PrepareRequest) (PrepareResult, error) {
	return prepareAttachments(context.Background(), req, true)
}

// EstimateSingleAttachment plans and estimates prepared tokens for one attachment using live
// file inspection and the same local preparation rules as PrepareAttachments without network uploads (IMP-F005).
func EstimateSingleAttachment(
	ws *workspace.Workspace,
	provider session.ProviderID,
	spec session.ModelSpec,
	prefs session.MediaPreferences,
	entry workspace.FileEntry,
	forcePureGoOffice bool,
) (session.AttachmentInput, int, error) {
	if ws != nil {
		live, err := ws.InspectAttachment(entry.RelPath)
		if err != nil {
			return session.AttachmentInput{}, 0, err
		}
		entry = live
	}
	att, err := PlanAttachment(provider, spec, prefs, entry, forcePureGoOffice)
	if err != nil {
		return session.AttachmentInput{}, 0, err
	}
	switch att.Transport {
	case session.TransportTextInline:
		formatted, err := buildTextInlinePart(ws, entry.RelPath)
		if err != nil {
			return session.AttachmentInput{}, 0, err
		}
		return att, workspace.EstimateTokens(session.KindText, int64(len(formatted)), 0), nil
	case session.TransportOfficeExtractedText:
		formatted, err := buildOfficeExtractedPart(ws, entry.RelPath, spec)
		if err != nil {
			return session.AttachmentInput{}, 0, err
		}
		return att, workspace.EstimateTokens(session.KindText, int64(len(formatted)), 0), nil
	case session.TransportBinaryInline, session.TransportGeminiFilesAPI:
		return att, workspace.EstimateTokens(entry.Kind, entry.SizeBytes, 0), nil
	default:
		return att, entry.EstimatedToks, nil
	}
}

func buildTextInlinePart(ws *workspace.Workspace, relPath string) (string, error) {
	if preview, used, err := ws.BuildStructuredPreview(relPath); err != nil {
		return "", err
	} else if used {
		return fmt.Sprintf("[Attached File (Smart Preview): %s]\n%s", relPath, preview), nil
	}

	txt, err := ws.ReadFileLines(relPath, 1, workspace.MaxReadLines)
	if err != nil {
		return "", err
	}
	note := ""
	if txt.Truncated {
		totalDesc := fmt.Sprintf("%d", txt.TotalLines)
		if !txt.TotalLinesKnown && txt.TotalLines > 0 {
			totalDesc = fmt.Sprintf(">=%d", txt.TotalLines)
		}
		note = fmt.Sprintf("\n[Note: truncated at L%d of %s; use read_file for further lines]", txt.EndLine, totalDesc)
	}
	return fmt.Sprintf("[Attached File: %s (L%d-L%d)]\n```\n%s```%s", txt.RelPath, txt.StartLine, txt.EndLine, txt.Content, note), nil
}

func buildOfficeExtractedPart(ws *workspace.Workspace, relPath string, spec session.ModelSpec) (string, error) {
	readLimit := int64(MaxOfficeArchiveBytes)
	switch strings.ToLower(filepathExtLower(relPath)) {
	case ".ipynb":
		readLimit = MaxNotebookBytes
	case ".pdf":
		readLimit = MaxPDFArchiveBytes
	}
	rawBytes, _, kind, err := ws.ReadBoundedMedia(relPath, readLimit)
	if err != nil {
		return "", err
	}
	var outline, body string
	label := "Office Document"
	switch kind {
	case session.KindOfficeDocx:
		outline, body, err = extractDocxRaw(rawBytes)
	case session.KindOfficeXlsx:
		outline, body, err = extractXlsxRaw(rawBytes)
	case session.KindOfficePptx:
		outline, body, err = extractPptxRaw(rawBytes)
	case session.KindOfficeHwpx:
		outline, body, err = extractHwpxRaw(rawBytes)
	case session.KindNotebookIpynb:
		label = "Jupyter Notebook"
		outline, body, err = extractIpynbRaw(rawBytes)
	case session.KindPDF:
		label = "PDF Document"
		outline, body, err = extractPDFRaw(rawBytes)
	default:
		return "", fmt.Errorf("%w: unsupported extracted document kind %q", ErrProviderUnsupportedMedia, kind)
	}
	if err != nil {
		return "", err
	}
	extracted := CapExtractedDocument(outline, body, EffectiveExtractedTextCap(spec))
	return fmt.Sprintf("[Attached %s (Extracted): %s]\n%s", label, relPath, extracted), nil
}

func filepathExtLower(relPath string) string {
	idx := strings.LastIndexByte(relPath, '.')
	slashIdx := strings.LastIndexAny(relPath, `/\`)
	if idx < 0 || idx < slashIdx {
		return ""
	}
	return strings.ToLower(relPath[idx:])
}

func prepareAttachments(ctx context.Context, req PrepareRequest, localOnly bool) (PrepareResult, error) {
	if req.Workspace == nil || len(req.RelPaths) == 0 {
		return PrepareResult{}, nil
	}

	var res PrepareResult
	inlineBinaryCount := 0
	seen := map[string]struct{}{}

	for _, rawRel := range req.RelPaths {
		indexed, ok := req.Workspace.FindEntry(rawRel)
		if !ok {
			return res, fmt.Errorf("attachment %q not found in indexed workspace", rawRel)
		}
		if _, dup := seen[indexed.RelPath]; dup {
			continue
		}
		seen[indexed.RelPath] = struct{}{}

		entry, err := req.Workspace.InspectAttachment(indexed.RelPath)
		if err != nil {
			return res, err
		}

		att, err := PlanAttachment(req.Provider, req.Model, req.MediaPrefs, entry, req.ForcePureGoOffice)
		if err != nil {
			return res, err
		}

		switch att.Transport {
		case session.TransportTextInline:
			formatted, err := buildTextInlinePart(req.Workspace, entry.RelPath)
			if err != nil {
				return res, err
			}
			res.Parts = append(res.Parts, llm.ContentPart{
				Kind:          llm.PartText,
				Text:          formatted,
				SourceRelPath: entry.RelPath,
			})
			res.EstimatedTokens += workspace.EstimateTokens(session.KindText, int64(len(formatted)), 0)

		case session.TransportOfficeExtractedText:
			formatted, err := buildOfficeExtractedPart(req.Workspace, entry.RelPath, req.Model)
			if err != nil {
				return res, err
			}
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
			if localOnly {
				res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, entry.SizeBytes, 0)
				break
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
			att.SizeBytes = int64(len(rawBytes))
			res.Parts = append(res.Parts, llm.ContentPart{
				Kind:          llm.PartInlineBinary,
				MimeType:      mime,
				Data:          rawBytes,
				SourceRelPath: entry.RelPath,
			})
			res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, int64(len(rawBytes)), 0)

		case session.TransportGeminiFilesAPI:
			if localOnly {
				res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, entry.SizeBytes, 0)
				break
			}
			limit := int64(req.MediaPrefs.MaxUploadMiB) * 1024 * 1024
			if limit <= 0 {
				limit = 200 * 1024 * 1024
			}
			rawBytes, mime, _, err := req.Workspace.ReadBoundedMedia(entry.RelPath, limit)
			if err != nil {
				return res, err
			}
			contentHash := sha256Hex(rawBytes)
			if reused, ok := findReusableRemoteRef(req.ExistingRemoteRefs, entry.RelPath, contentHash); ok {
				if reused.MimeType != "" {
					att.MimeType = reused.MimeType
				} else {
					att.MimeType = mime
				}
				att.SizeBytes = int64(len(rawBytes))
				res.Parts = append(res.Parts, llm.ContentPart{
					Kind:          llm.PartFileURI,
					MimeType:      att.MimeType,
					FileURI:       reused.FileURI,
					SourceRelPath: entry.RelPath,
				})
				res.EstimatedTokens += workspace.EstimateTokens(entry.Kind, int64(len(rawBytes)), 0)
				break
			}
			if req.FilesClient == nil {
				return res, errors.New("GeminiFilesClient is not configured")
			}
			ref, err := req.FilesClient.UploadAndAwaitActiveTracked(ctx, req.BaseURL, req.Vault, entry.RelPath, mime, rawBytes, req.OnMediaStatus, req.OnRemoteRefUpdate)
			if ref.RemoteName != "" {
				res.NewRemoteRefs = append(res.NewRemoteRefs, ref)
			}
			if err != nil {
				return res, err
			}
			att.MimeType = ref.MimeType
			att.SizeBytes = int64(len(rawBytes))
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

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func findReusableRemoteRef(refs []session.RemoteFileRef, relPath, contentSHA256 string) (session.RemoteFileRef, bool) {
	if contentSHA256 == "" {
		return session.RemoteFileRef{}, false
	}
	now := time.Now()
	for i := len(refs) - 1; i >= 0; i-- {
		r := refs[i]
		if !strings.EqualFold(r.LocalRelPath, relPath) || r.State != session.RemoteStateActive || r.FileURI == "" {
			continue
		}
		// DBG-F009: Require matching non-empty ContentSHA256 so edited media and legacy hash-less refs re-upload.
		if r.ContentSHA256 == "" || !strings.EqualFold(r.ContentSHA256, contentSHA256) {
			continue
		}
		if exp, err := time.Parse(time.RFC3339, r.ExpiresAt); err == nil && now.Before(exp) {
			return r, true
		}
	}
	return session.RemoteFileRef{}, false
}
