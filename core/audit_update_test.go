package core
import ("context";"net/http";"net/http/httptest";"strconv";"strings";"testing")
func TestAuditDownloadRejectsOversize(t *testing.T) {
 sum:=strings.Repeat("ab",32)
 if _,err:=downloadAsset(context.Background(),UpdateInfo{AssetName:"p.zip",AssetSize:maxUpdateDownloadBytes+1,SHA256:sum},t.TempDir(),nil);err==nil{t.Fatal("oversize metadata accepted")}
 srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Length",strconv.FormatInt(maxUpdateDownloadBytes+1,10));w.WriteHeader(http.StatusOK)}))
 defer srv.Close()
 if _,err:=downloadAsset(context.Background(),UpdateInfo{AssetName:"p.zip",AssetURL:srv.URL,SHA256:sum},t.TempDir(),nil);err==nil{t.Fatal("oversize response accepted")}
}
