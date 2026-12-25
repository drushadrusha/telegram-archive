package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/tg"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSavedMessagesUploads(t *testing.T) {
	fixture(t)
	set("owner", "42")
	mediaDir := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(mediaDir, 0700); err != nil {
		t.Fatal(err)
	}
	a := &archiveRPC{archive: db, media: mediaDir, self: 42, access: grant{account: "main"}}
	now := 1770000000

	// 1. Chunked photo upload + real dimensions + upload.getFile readback.
	pngBytes := makeTestPNG(t, 64, 32)
	half := len(pngBytes) / 2
	if err := a.saveUploadPart(101, 0, pngBytes[:half]); err != nil {
		t.Fatal(err)
	}
	if err := a.saveUploadPart(101, 1, pngBytes[half:]); err != nil {
		t.Fatal(err)
	}
	mmPhoto, assets, err := a.resolveInputMedia(&tg.InputMediaUploadedPhoto{
		File: &tg.InputFile{ID: 101, Parts: 2, Name: "shot.png"},
	}, now)
	if err != nil {
		t.Fatalf("photo resolve: %v", err)
	}
	photo := mmPhoto.(*tg.MessageMediaPhoto).Photo.(*tg.Photo)
	ps := photo.Sizes[0].(*tg.PhotoSize)
	if ps.W != 64 || ps.H != 32 {
		t.Fatalf("expected 64x32 photo, got %dx%d", ps.W, ps.H)
	}
	if _, _, err := a.appendSavedMediaMessage("photo cap", 0, nil, 0, mmPhoto, assets...); err != nil {
		t.Fatal(err)
	}
	gotFile, err := a.file(tg.UploadGetFileRequest{
		Location: &tg.InputPhotoFileLocation{ID: photo.ID, AccessHash: photo.AccessHash, ThumbSize: "x"},
		Limit:    1024,
	})
	if err != nil || !bytes.Equal(gotFile.(*tg.UploadFile).Bytes, pngBytes) {
		t.Fatalf("photo getFile mismatch: err=%v len=%d want=%d", err, len(gotFile.(*tg.UploadFile).Bytes), len(pngBytes))
	}

	// 2. Document classifications (file, video, voice, round video note).
	cases := []struct {
		fileID int64
		mime   string
		attrs  []tg.DocumentAttributeClass
		kind   string
		voice  bool
		round  bool
		video  bool
	}{
		{201, "application/pdf", []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "doc.pdf"}}, "Files", false, false, false},
		{202, "video/mp4", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{W: 1280, H: 720, Duration: 5}}, "Videos", false, false, true},
		{203, "audio/ogg", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{Voice: true, Duration: 3}}, "Voice", true, false, false},
		{204, "video/mp4", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{RoundMessage: true, W: 384, H: 384, Duration: 4}}, "Video messages", false, true, false},
	}
	for _, tc := range cases {
		payload := []byte("payload-" + tc.kind)
		if err := a.saveUploadPart(tc.fileID, 0, payload); err != nil {
			t.Fatal(err)
		}
		mm, assets, err := a.resolveInputMedia(&tg.InputMediaUploadedDocument{
			File:       &tg.InputFile{ID: tc.fileID, Parts: 1, Name: "f"},
			MimeType:   tc.mime,
			Attributes: tc.attrs,
		}, now)
		if err != nil {
			t.Fatalf("%s resolve: %v", tc.kind, err)
		}
		md := mm.(*tg.MessageMediaDocument)
		if assets[0].Kind != tc.kind || md.Voice != tc.voice || md.Round != tc.round || md.Video != tc.video {
			t.Fatalf("%s mismatch: asset=%+v md={voice:%v round:%v video:%v}", tc.kind, assets[0], md.Voice, md.Round, md.Video)
		}
		if _, _, err := a.appendSavedMediaMessage("", 0, nil, 0, mm, assets...); err != nil {
			t.Fatal(err)
		}
		doc := md.Document.(*tg.Document)
		gotDoc, err := a.file(tg.UploadGetFileRequest{
			Location: &tg.InputDocumentFileLocation{ID: doc.ID, AccessHash: doc.AccessHash},
			Limit:    1024,
		})
		if err != nil || !bytes.Equal(gotDoc.(*tg.UploadFile).Bytes, payload) {
			t.Fatalf("%s getFile mismatch: err=%v", tc.kind, err)
		}
	}

	// 3. Geo point & contact.
	geo, _, err := a.resolveInputMedia(&tg.InputMediaGeoPoint{
		GeoPoint: &tg.InputGeoPoint{Lat: 43.2389, Long: 76.8897},
	}, now)
	if err != nil {
		t.Fatalf("geo: %v", err)
	}
	if _, ok := geo.(*tg.MessageMediaGeo); !ok {
		t.Fatalf("expected MessageMediaGeo, got %T", geo)
	}
	contact, _, err := a.resolveInputMedia(&tg.InputMediaContact{
		PhoneNumber: "+10000000000",
		FirstName:   "Test",
	}, now)
	if err != nil {
		t.Fatalf("contact: %v", err)
	}
	if _, ok := contact.(*tg.MessageMediaContact); !ok {
		t.Fatalf("expected MessageMediaContact, got %T", contact)
	}
}
