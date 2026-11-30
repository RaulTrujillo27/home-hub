package meals_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

func pngBytes(t testing.TB) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.RGBA{200, 10, 10, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpegBytes(t testing.TB) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// webpBytes is a minimal lossless WebP header (enough to be recognized).
func webpBytes() []byte {
	b := []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")
	return b
}

func fileToken(t *testing.T, a *api, user string) string {
	t.Helper()
	status, body := a.do(http.MethodPost, "/api/files/token", user, nil)
	if status != 200 {
		t.Fatalf("file token for %s: %d %s", user, status, body)
	}
	var out struct{ Token string }
	a.mustJSON(body, &out)
	return out.Token
}

// D1: the photo is a protected file: no download without a session nor with
// the file token of someone from another house (nor with the module
// disabled); members of the house download it and its thumbnails.
func TestRecipePhotoIsProtected(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	status, body := a.multipart(http.MethodPost, recipesURL, coretest.Alice,
		map[string]any{"household": coretest.HouseA, "title": "Pizza", "servings": 2, "ingredients": []string{"1 masa"}}, "pizza.png", pngBytes(t))
	if status != 200 {
		t.Fatalf("create with photo: %d %s", status, body)
	}
	var rec struct {
		ID    string
		Photo string
	}
	a.mustJSON(body, &rec)
	if rec.Photo == "" {
		t.Fatalf("no photo in %s", body)
	}
	file := "/api/files/meals_recipes/" + rec.ID + "/" + rec.Photo
	get := func(url string) int {
		t.Helper()
		status, _ := a.do(http.MethodGet, url, "", nil)
		return status
	}
	if s := get(file); s != 404 {
		t.Fatalf("without token: %d", s)
	}
	for _, user := range []string{coretest.Bob, coretest.Admin} {
		token := fileToken(t, a, user)
		for _, url := range []string{file + "?token=" + token, file + "?thumb=200x200&token=" + token, file + "?thumb=800x0&token=" + token} {
			if s := get(url); s != 404 {
				t.Fatalf("%s with own token %s: %d", user, url, s)
			}
		}
	}
	carol := fileToken(t, a, coretest.Carol)
	for _, url := range []string{file + "?token=" + carol, file + "?thumb=200x200&token=" + carol, file + "?thumb=800x0&token=" + carol} {
		if s := get(url); s != 200 {
			t.Fatalf("member of the house %s: %d", url, s)
		}
	}

	// Module disabled: not even the members.
	if status, _ := a.do(http.MethodPut, "/api/hub/households/"+coretest.HouseA+"/modules/meals", coretest.Alice, map[string]any{"enabled": false}); status != 200 {
		t.Fatal("disable")
	}
	if s := get(file + "?token=" + fileToken(t, a, coretest.Alice)); s != 404 {
		t.Fatalf("module disabled: %d", s)
	}
}

func TestRecipePhotoTypesAndSize(t *testing.T) {
	w := mealsWorld(t, true)
	a := newAPI(t, w)
	fields := map[string]any{"household": coretest.HouseA, "title": "Pizza", "servings": 2}
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00!\xf9\x04\x00\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	big := append(pngBytes(t), make([]byte, 5<<20)...)
	bad := []struct {
		name, filename string
		data           []byte
		msg            string
	}{
		{"gif", "foto.gif", gif, "La foto debe ser JPEG, PNG o WebP."},
		{"text named .jpg", "foto.jpg", []byte("esto no es una imagen"), "La foto debe ser JPEG, PNG o WebP."},
		{"svg named .png", "foto.png", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "La foto debe ser JPEG, PNG o WebP."},
		{"over 5 MB", "foto.png", big, "La foto no puede superar 5 MB."},
	}
	before := a.count("meals_recipes", nil)
	for _, c := range bad {
		status, body := a.multipart(http.MethodPost, recipesURL, coretest.Alice, fields, c.filename, c.data)
		if status != 400 || !strings.Contains(body, c.msg) {
			t.Errorf("%s: %d %.300s, want 400 %q", c.name, status, body, c.msg)
		}
	}
	if a.count("meals_recipes", nil) != before {
		t.Fatal("recipes with invalid photos were created")
	}
	for name, data := range map[string][]byte{"foto.jpg": jpegBytes(t), "foto.webp": webpBytes(), "foto.png": pngBytes(t)} {
		if status, body := a.multipart(http.MethodPost, recipesURL, coretest.Alice, fields, name, data); status != 200 {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	// Replacing the photo of an existing recipe is checked too.
	if status, body := a.multipart(http.MethodPatch, recipesURL+"/"+recipeLentejasA, coretest.Carol, nil, "foto.gif", gif); status != 400 || !strings.Contains(body, "JPEG, PNG o WebP") {
		t.Fatalf("update with gif: %d %s", status, body)
	}
	if status, body := a.multipart(http.MethodPatch, recipesURL+"/"+recipeLentejasA, coretest.Carol, nil, "foto.png", pngBytes(t)); status != 200 {
		t.Fatalf("update with png: %d %s", status, body)
	}
	// And removing it.
	if status, body := a.do(http.MethodPatch, recipesURL+"/"+recipeLentejasA, coretest.Carol, map[string]any{"photo": nil}); status != 200 || !strings.Contains(body, `"photo":""`) {
		t.Fatalf("remove photo: %d %s", status, body)
	}
}
