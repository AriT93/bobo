package browser

import (
	"context"
	"strconv"
	"time"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

func (b *Browser) SetFiles(ctx context.Context, origin string, f Field, files []*engine.Upload) error {
	if a := b.active(); a != b {
		return a.SetFiles(ctx, origin, f, files)
	}
	if err := engine.CheckFiles(origin, f, files); err != nil {
		return err
	}
	paths, err := engine.Paths(files)
	if err != nil {
		return err
	}
	ctx, cancel := b.opCtx(ctx, 30*time.Second)
	defer cancel()
	b.private.Store(true)
	watch := pagejs.WatchFiles(origin, f.Doc, f.Selector, files)
	r, err := chromedp.Call(ctx, runtime.Evaluate, runtime.EvaluateParams{Expression: watch.Node})
	finish := func(accepted string) (bool, error) {
		ctx, cancel := context.WithTimeout(b.tab, 5*time.Second)
		defer cancel()
		check := watch.Finish + "(" + accepted + ")"
		ok, verifyErr := chromedp.Run(ctx, chromedp.Evaluate[bool](check))
		return ok, verifyErr
	}
	if err != nil || r.Result == nil || r.Result.ObjectID == "" {
		finish("null")
		return engine.ErrFillAborted
	}
	id := r.Result.ObjectID
	defer chromedp.Call(ctx, runtime.ReleaseObject, runtime.ReleaseObjectParams{ObjectID: id})
	if len(paths) == 0 {
		// Chromium can leave the selection intact for an empty CDP list.
		result, callErr := chromedp.Call(ctx, runtime.CallFunctionOn, runtime.CallFunctionOnParams{
			ObjectID: id,
			FunctionDeclaration: `function(){
 if(!this.files.length)return;
 this.value="";
 this.dispatchEvent(new Event("input",{bubbles:true,composed:true}));
 this.dispatchEvent(new Event("change",{bubbles:true}));
 }`,
		})
		err = callErr
		if err == nil && result.ExceptionDetails != nil {
			err = engine.ErrUnreadable
		}
	} else {
		_, err = chromedp.Call(ctx, dom.SetFileInputFiles, dom.SetFileInputFilesParams{Files: paths, ObjectID: id})
	}
	ok, verifyErr := finish(strconv.FormatBool(err == nil))
	if err != nil || verifyErr != nil || !ok {
		return engine.ErrUnreadable
	}
	return nil
}
