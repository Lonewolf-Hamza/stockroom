package io.github.lonewolfhamza.stockroom;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.print.PrintAttributes;
import android.print.PrintManager;
import android.util.Base64;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.TextView;
import android.widget.Toast;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Stockroom for Android: the company's Stockroom in the app's own window. The app keeps no data
 * of its own: everything is read from and saved to the Stockroom server, so phones and computers
 * always show the same inventory.
 */
public class MainActivity extends Activity {
    private static final int PICK_FILE = 1;
    private static final int SAVE_FILE = 2;
    private static final int OK = 0, NOT_STOCKROOM = 1, UNREACHABLE = 2;

    private WebView web;
    private View connect, offline, loading;
    private EditText address;
    private TextView error, offlineMessage;
    private Button connectButton;

    private SharedPreferences prefs;
    private String server; // e.g. http://192.168.1.20:8080/
    private ValueCallback<Uri[]> fileCallback;
    private byte[] fileToSave;
    private boolean clearHistory;

    private final ExecutorService background = Executors.newSingleThreadExecutor();
    private final Handler ui = new Handler(Looper.getMainLooper());

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(R.layout.activity_main);
        web = findViewById(R.id.web);
        connect = findViewById(R.id.connect);
        offline = findViewById(R.id.offline);
        loading = findViewById(R.id.loading);
        address = findViewById(R.id.address);
        error = findViewById(R.id.error);
        offlineMessage = findViewById(R.id.offlineMessage);
        connectButton = findViewById(R.id.connectButton);

        connectButton.setOnClickListener(v -> connectTyped());
        address.setOnEditorActionListener((v, action, ev) -> {
            if (action == EditorInfo.IME_ACTION_GO) {
                connectTyped();
                return true;
            }
            return false;
        });
        findViewById(R.id.retry).setOnClickListener(v -> openServer());
        findViewById(R.id.change).setOnClickListener(v -> showConnect(server, null));

        setUpWebView();
        prefs = getSharedPreferences("stockroom", MODE_PRIVATE);
        server = prefs.getString("server", null);
        if (!handleLink(getIntent())) {
            if (server == null) showConnect(null, null);
            else openServer();
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        handleLink(intent);
    }

    // ---- Which Stockroom ----

    /** "Open in the app" on the download page: stockroom://connect?server=http://192.168.1.20:8080/ */
    private boolean handleLink(Intent intent) {
        Uri data = intent == null ? null : intent.getData();
        if (data == null || !"stockroom".equals(data.getScheme())) return false;
        String wanted = normalize(data.getQueryParameter("server"));
        if (wanted == null) {
            if (server == null) showConnect(null, "That link didn't include a Stockroom address. Type it here instead.");
            return true;
        }
        if (server != null && !server.equals(wanted)) {
            new AlertDialog.Builder(this)
                    .setTitle("Switch Stockroom?")
                    .setMessage("This app is connected to " + plain(server) + ".\n\nConnect it to " + plain(wanted) + " instead?")
                    .setPositiveButton("Switch", (d, w) -> check(wanted))
                    .setNegativeButton("Cancel", null)
                    .show();
            return true;
        }
        check(wanted);
        return true;
    }

    private void connectTyped() {
        String typed = address.getText().toString();
        String addr = normalize(typed);
        if (addr == null) {
            showConnect(typed, typed.trim().isEmpty()
                    ? "Type the address of your company's Stockroom."
                    : "That doesn't look like an address. It looks like 192.168.1.20:8080 or stockroom.yourcompany.local");
            return;
        }
        InputMethodManager imm = (InputMethodManager) getSystemService(Context.INPUT_METHOD_SERVICE);
        imm.hideSoftInputFromWindow(address.getWindowToken(), 0);
        check(addr);
    }

    /** Turns what people type ("192.168.1.20:8080", "stockroom.company.local") into http://host:port/ */
    static String normalize(String in) {
        if (in == null) return null;
        String s = in.trim();
        if (s.isEmpty()) return null;
        if (!s.contains("://")) s = "http://" + s;
        Uri u = Uri.parse(s);
        String scheme = u.getScheme() == null ? "" : u.getScheme().toLowerCase();
        String host = u.getHost();
        if (!(scheme.equals("http") || scheme.equals("https")) || host == null || host.isEmpty() || host.contains(" ")) return null;
        if (host.contains(":") && !host.startsWith("[")) host = "[" + host + "]";
        return scheme + "://" + host + (u.getPort() > 0 ? ":" + u.getPort() : "") + "/";
    }

    /** Makes sure a Stockroom answers there (trying Stockroom's usual port 8080 too), then opens it. */
    private void check(String addr) {
        showConnect(plain(addr), null);
        connectButton.setEnabled(false);
        connectButton.setText("Connecting…");
        background.execute(() -> {
            String found = null;
            int result = status(addr);
            if (result == OK) found = addr;
            Uri u = Uri.parse(addr);
            if (found == null && result == UNREACHABLE && u.getPort() < 0 && "http".equals(u.getScheme())) {
                String alt = "http://" + u.getHost() + ":8080/";
                if (status(alt) == OK) found = alt;
            }
            String ok = found;
            ui.post(() -> {
                connectButton.setEnabled(true);
                connectButton.setText("Connect");
                if (ok == null) {
                    showConnect(plain(addr), result == NOT_STOCKROOM
                            ? "Something answered at " + plain(addr) + ", but it isn't Stockroom. Check the address with your Admin."
                            : "Can't reach Stockroom at " + plain(addr) + ". Check that this phone is on the office Wi-Fi (or VPN) and that the Stockroom server is on.");
                    return;
                }
                if (!ok.equals(server)) CookieManager.getInstance().removeAllCookies(null); // signed in elsewhere: start fresh
                server = ok;
                prefs.edit().putString("server", ok).apply();
                clearHistory = true; // Back shouldn't lead to the old server's pages
                connect.setVisibility(View.GONE);
                offline.setVisibility(View.GONE);
                web.setVisibility(View.VISIBLE);
                web.loadUrl(ok);
            });
        });
    }

    private static int status(String base) {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(base + "api/status").openConnection();
            c.setConnectTimeout(6000);
            c.setReadTimeout(6000);
            if (c.getResponseCode() != 200) return NOT_STOCKROOM;
            try (InputStream in = c.getInputStream()) {
                ByteArrayOutputStream out = new ByteArrayOutputStream();
                byte[] buf = new byte[4096];
                int n;
                while ((n = in.read(buf)) > 0 && out.size() < 65536) out.write(buf, 0, n);
                return out.toString("UTF-8").contains("\"version\"") ? OK : NOT_STOCKROOM;
            }
        } catch (Exception e) {
            return UNREACHABLE;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    private static String plain(String addr) {
        return addr.replaceFirst("^http://", "").replaceFirst("/$", "");
    }

    private boolean sameServer(Uri u) {
        if (server == null || u == null || u.getHost() == null) return false;
        Uri s = Uri.parse(server);
        return s.getScheme().equalsIgnoreCase(u.getScheme()) && s.getHost().equalsIgnoreCase(u.getHost()) && port(s) == port(u);
    }

    private static int port(Uri u) {
        if (u.getPort() > 0) return u.getPort();
        return "https".equalsIgnoreCase(u.getScheme()) ? 443 : 80;
    }

    // ---- Screens ----

    private void showConnect(String prefill, String problem) {
        web.setVisibility(View.GONE);
        offline.setVisibility(View.GONE);
        loading.setVisibility(View.GONE);
        connect.setVisibility(View.VISIBLE);
        if (prefill != null) address.setText(plain(prefill));
        error.setText(problem == null ? "" : problem);
        error.setVisibility(problem == null ? View.GONE : View.VISIBLE);
    }

    private void showOffline(String why) {
        web.setVisibility(View.GONE);
        connect.setVisibility(View.GONE);
        loading.setVisibility(View.GONE);
        offline.setVisibility(View.VISIBLE);
        offlineMessage.setText("Stockroom at " + plain(server) + " didn't answer (" + why + ").\n\nCheck that this phone is on the office Wi-Fi (or VPN) and that the Stockroom server is on.");
    }

    private void openServer() {
        connect.setVisibility(View.GONE);
        offline.setVisibility(View.GONE);
        web.setVisibility(View.VISIBLE);
        String now = web.getUrl();
        if (now != null && sameServer(Uri.parse(now))) web.reload();
        else web.loadUrl(server);
    }

    // ---- The Stockroom window ----

    private void setUpWebView() {
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setUserAgentString(s.getUserAgentString() + " StockroomAndroid/" + BuildConfigVersion.name(this));
        CookieManager.getInstance().setAcceptCookie(true);
        web.addJavascriptInterface(new Bridge(), "StockroomAndroid");

        web.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                Uri u = req.getUrl();
                if (sameServer(u)) return false;
                if ("stockroom".equals(u.getScheme())) {
                    handleLink(new Intent(Intent.ACTION_VIEW, u));
                    return true;
                }
                try { // anything else (help pages, the download link) opens in the browser
                    startActivity(new Intent(Intent.ACTION_VIEW, u));
                } catch (ActivityNotFoundException ignored) {
                }
                return true;
            }

            @Override
            public void onPageStarted(WebView view, String url, android.graphics.Bitmap icon) {
                loading.setVisibility(View.VISIBLE);
            }

            @Override
            public void onPageFinished(WebView view, String url) {
                loading.setVisibility(View.GONE);
                if (clearHistory) {
                    clearHistory = false;
                    view.clearHistory();
                }
                // Printing an invoice ("Print or save as PDF") goes to Android's print screen.
                view.evaluateJavascript("window.print=function(){StockroomAndroid.print()};", null);
            }

            @Override
            public void onReceivedError(WebView view, WebResourceRequest req, WebResourceError err) {
                if (req.isForMainFrame()) showOffline(String.valueOf(err.getDescription()));
            }
        });

        web.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onShowFileChooser(WebView view, ValueCallback<Uri[]> callback, FileChooserParams params) {
                if (fileCallback != null) fileCallback.onReceiveValue(null);
                fileCallback = callback;
                try {
                    startActivityForResult(params.createIntent(), PICK_FILE);
                } catch (ActivityNotFoundException e) {
                    fileCallback = null;
                    return false;
                }
                return true;
            }
        });

        // Ordinary links to files open in the browser, which downloads them.
        web.setDownloadListener((url, ua, disposition, mime, length) -> {
            if (url.startsWith("http")) {
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
                } catch (ActivityNotFoundException ignored) {
                }
            }
        });
    }

    /** What the Stockroom pages can ask of the app. Only pages from the connected server may use it. */
    private class Bridge {
        @JavascriptInterface
        public void saveFile(String name, String mime, String base64) {
            byte[] bytes = Base64.decode(base64, Base64.DEFAULT);
            ui.post(() -> {
                if (!trusted()) return;
                fileToSave = bytes;
                Intent i = new Intent(Intent.ACTION_CREATE_DOCUMENT)
                        .addCategory(Intent.CATEGORY_OPENABLE)
                        .setType(mime == null || mime.isEmpty() ? "application/octet-stream" : mime)
                        .putExtra(Intent.EXTRA_TITLE, name);
                try {
                    startActivityForResult(i, SAVE_FILE);
                } catch (ActivityNotFoundException e) {
                    fileToSave = null;
                    Toast.makeText(MainActivity.this, "This phone can't save files.", Toast.LENGTH_LONG).show();
                }
            });
        }

        @JavascriptInterface
        public void print() {
            ui.post(() -> {
                if (!trusted()) return;
                PrintManager pm = (PrintManager) getSystemService(Context.PRINT_SERVICE);
                String title = web.getTitle() == null ? "Stockroom" : web.getTitle();
                pm.print(title, web.createPrintDocumentAdapter(title), new PrintAttributes.Builder().build());
            });
        }

        @JavascriptInterface
        public void changeServer() {
            ui.post(() -> {
                if (trusted()) showConnect(server, null);
            });
        }

        private boolean trusted() {
            String now = web.getUrl();
            return now != null && sameServer(Uri.parse(now));
        }
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request == PICK_FILE) {
            if (fileCallback != null) fileCallback.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result, data));
            fileCallback = null;
        } else if (request == SAVE_FILE) {
            byte[] bytes = fileToSave;
            fileToSave = null;
            if (result != RESULT_OK || data == null || data.getData() == null || bytes == null) return;
            try (OutputStream out = getContentResolver().openOutputStream(data.getData())) {
                out.write(bytes);
                Toast.makeText(this, "Saved.", Toast.LENGTH_SHORT).show();
            } catch (Exception e) {
                Toast.makeText(this, "Couldn't save the file: " + e.getMessage(), Toast.LENGTH_LONG).show();
            }
        }
    }

    @Override
    public void onBackPressed() {
        if (web.getVisibility() == View.VISIBLE && web.canGoBack()) {
            web.goBack();
        } else if (connect.getVisibility() == View.VISIBLE && server != null) {
            openServer(); // backed out of "change server": keep the one we had
        } else {
            super.onBackPressed();
        }
    }

    @Override
    protected void onPause() {
        super.onPause();
        CookieManager.getInstance().flush(); // stay signed in after the app is closed
        web.onPause();
    }

    @Override
    protected void onResume() {
        super.onResume();
        web.onResume();
    }

    /** The app's version, for the user agent (no BuildConfig needed). */
    static final class BuildConfigVersion {
        static String name(Context c) {
            try {
                return c.getPackageManager().getPackageInfo(c.getPackageName(), 0).versionName;
            } catch (Exception e) {
                return "0";
            }
        }
    }
}
