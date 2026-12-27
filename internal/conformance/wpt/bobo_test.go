package wpt

import (
"os"
"path/filepath"
"testing"
)

func TestBoboTrees(t *testing.T){
 dir:=os.Getenv("BOBO_WPT_DIR")
 if dir==""{t.Skip("BOBO_WPT_DIR unset")}
 paths,err:=filepath.Glob(filepath.Join(dir,filepath.FromSlash(treeDir),"*.dat"))
 if len(paths)==0{paths,err=filepath.Glob(filepath.Join(dir,"*.dat"))}
 if err!=nil||len(paths)==0{t.Fatal("missing tree fixtures",err)}
 total,pass:=0,0
 for _,path:=range paths{
 data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 for i,tc:=range parseDat(string(data)){
 total++
 got,err:=runBobo(tc,false)
 bytewise,err2:=runBobo(tc,true)
 if got!=bytewise||err!=err2{t.Errorf("%s#%d bytewise mismatch %q %q %v %v",filepath.Base(path),i+1,got,bytewise,err,err2)}
 if err!=nil||got!=tc.document{t.Logf("%s#%d %q %v got %q want %q",filepath.Base(path),i+1,tc.data,err,got,tc.document)}else{pass++}
 }
 }
 t.Logf("passed %d/%d",pass,total)
}
