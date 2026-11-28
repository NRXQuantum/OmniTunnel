package com.omnitunnel.app;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

import java.io.File;
import java.net.HttpURLConnection;
import java.net.URL;

public class MainActivity extends Activity {
    private static final String DASHBOARD_URL = "http://127.0.0.1:4040";
    private WebView webView;
    private Process engineProcess;

    @SuppressLint("SetJavaScriptEnabled")
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        webView = new WebView(this);
        WebSettings settings = webView.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(true);

        webView.setWebChromeClient(new WebChromeClient());
        webView.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                Uri uri = request.getUrl();
                if (uri != null && !"127.0.0.1".equals(uri.getHost())) {
                    startActivity(new Intent(Intent.ACTION_VIEW, uri));
                    return true;
                }
                return false;
            }
        });

        setContentView(webView);
        startEngineAndLoad();
    }

    private void startEngineAndLoad() {
        new Thread(() -> {
            try {
                File bin = new File(getApplicationInfo().nativeLibraryDir, "libomnitunnel.so");
                if (bin.exists()) {
                    ProcessBuilder pb = new ProcessBuilder(
                            bin.getAbsolutePath(), "ui", "--no-open", "--port", "4040"
                    );
                    pb.environment().put("OMNITUNNEL_HOME", getFilesDir().getAbsolutePath());
                    pb.environment().put("HOME", getFilesDir().getAbsolutePath());
                    pb.redirectErrorStream(true);
                    engineProcess = pb.start();
                }

                // Wait until local HTTP server responds
                for (int i = 0; i < 40; i++) {
                    if (isServerReady()) break;
                    Thread.sleep(150);
                }
            } catch (Exception ignored) {
            }

            runOnUiThread(() -> webView.loadUrl(DASHBOARD_URL));
        }).start();
    }

    private boolean isServerReady() {
        try {
            HttpURLConnection conn = (HttpURLConnection) new URL(DASHBOARD_URL + "/api/health").openConnection();
            conn.setConnectTimeout(300);
            conn.setReadTimeout(300);
            int code = conn.getResponseCode();
            conn.disconnect();
            return code == 200;
        } catch (Exception e) {
            return false;
        }
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
        } else {
            super.onBackPressed();
        }
    }

    @Override
    protected void onDestroy() {
        if (engineProcess != null) {
            engineProcess.destroy();
        }
        super.onDestroy();
    }
}
