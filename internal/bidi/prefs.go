package bidi

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/AriT93/bobo/internal/safefile"
)

// Only manage profiles created by bobo. In particular, never replace
// user.js in an existing desktop Firefox profile.
const marker = ".bobo-firefox"

func prepareProfile(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	if len(entries) != 0 {
		info, err := os.Lstat(filepath.Join(dir, marker))
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("use an empty directory or a bobo Firefox profile: %s", dir)
		}
	} else if err := os.WriteFile(filepath.Join(dir, marker), nil, 0600); err != nil {
		return err
	}
	return nil
}

func writePrefs(dir string) error {
	return safefile.Replace(filepath.Join(dir, "user.js"), func(w io.Writer) error {
		_, err := io.WriteString(w, preferences)
		return err
	})
}

const preferences = `user_pref("toolkit.telemetry.enabled", false);
user_pref("toolkit.telemetry.unified", false);
user_pref("datareporting.healthreport.uploadEnabled", false);
user_pref("datareporting.policy.dataSubmissionEnabled", false);
user_pref("app.shield.optoutstudies.enabled", false);
user_pref("app.update.auto", false);
user_pref("app.update.enabled", false);
user_pref("app.update.background.enabled", false);
user_pref("extensions.update.enabled", false);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.startup.page", 0);
user_pref("browser.startup.homepage", "about:blank");
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.newtabpage.enabled", false);
user_pref("browser.sessionstore.resume_from_crash", false);
// Cached history restores can omit navigationCommitted.
user_pref("browser.sessionhistory.max_total_viewers", 0);
user_pref("startup.homepage_welcome_url", "");
user_pref("startup.homepage_welcome_url.additional", "");
user_pref("network.captive-portal-service.enabled", false);
user_pref("network.connectivity-service.enabled", false);
user_pref("network.prefetch-next", false);
user_pref("network.dns.disablePrefetch", true);
user_pref("network.predictor.enabled", false);
user_pref("network.http.speculative-parallel-limit", 0);
user_pref("browser.urlbar.speculativeConnect.enabled", false);
user_pref("network.lna.enabled", true);
user_pref("network.lna.blocking", true);
user_pref("network.lna.block_insecure_contexts", true);
user_pref("network.lna.websocket.enabled", true);
user_pref("network.lna.allow_top_level_navigation", false);
// A frame of another origin cannot navigate the top without a click in it.
user_pref("dom.security.framebusting_intervention.enabled", true);
user_pref("network.lna.local-network-to-localhost.skip-checks", false);
user_pref("network.protocol-handler.external-default", false);
user_pref("network.protocol-handler.external.mailto", false);
user_pref("network.protocol-handler.external.tel", false);
user_pref("network.protocol-handler.external.webcal", false);
user_pref("network.protocol-handler.external.irc", false);
user_pref("network.protocol-handler.external.ircs", false);
user_pref("network.protocol-handler.external.news", false);
user_pref("network.protocol-handler.external.nntp", false);
user_pref("network.protocol-handler.external.snews", false);
user_pref("network.protocol-handler.external.sms", false);
user_pref("media.peerconnection.enabled", false);
user_pref("dom.webnotifications.enabled", false);
user_pref("geo.enabled", false);
user_pref("permissions.default.camera", 2);
user_pref("permissions.default.microphone", 2);
user_pref("permissions.default.geo", 2);
user_pref("permissions.default.desktop-notification", 2);
user_pref("signon.rememberSignons", false);
user_pref("browser.download.useDownloadDir", false);
user_pref("browser.download.always_ask_before_handling_new_types", true);
user_pref("browser.download.alwaysOpenPanel", false);
user_pref("browser.helperApps.deleteTempFileOnExit", true);
user_pref("browser.download.open_pdf_attachments_inline", true);
user_pref("browser.link.open_newwindow", 3);
user_pref("browser.link.open_newwindow.restriction", 0);
user_pref("dom.disable_open_during_load", false);
// These open dialogs that BiDi does not report, so a load would wait forever.
// bobo refuses insecure forms itself.
user_pref("security.warn_submit_secure_to_insecure", false);
user_pref("security.osclientcerts.autoload", false);
user_pref("print.enabled", false);
`
