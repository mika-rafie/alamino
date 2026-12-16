// The window check's probe. The check program runs this inside the real page
// of the real window, then reads the answer it posts back.
//
// It adds, on purpose, the things the window's policy must refuse, and reports
// what happened to each. The check program replaces the one placeholder below
// with the text the interface must show.
(async () => {
  if (window.__windowcheck) {
    return;
  }
  window.__windowcheck = true;

  const post = (kind, data) => {
    window._wails.invoke("windowcheck:" + JSON.stringify({ kind, data }));
  };
  const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

  try {
    const expectedText = __EXPECTED_TEXT__;
    const seen = {};

    // The interface is drawn, and shows what it read from the Go side.
    const deadline = Date.now() + 15000;
    let text = "";
    while (Date.now() < deadline) {
      text = document.getElementById("root")?.textContent ?? "";
      if (text.includes(expectedText)) {
        break;
      }
      await wait(100);
    }
    seen.interfaceText = text.slice(0, 400);
    seen.interfaceShowsTheVersion = text.includes(expectedText);
    seen.startAddress = window.location.href;

    // An inline script that the check program wrote into index.html.
    seen.inlineScriptInThePageRan = document.documentElement.getAttribute("data-windowcheck-inline") === "ran";

    const violations = [];
    document.addEventListener("securitypolicyviolation", (event) => {
      violations.push({ directive: event.effectiveDirective, blocked: String(event.blockedURI).slice(0, 80) });
    });
    // From here on, every violation is one this probe caused.
    post("probing", null);
    await wait(200);

    // Scripts.
    const script = document.createElement("script");
    script.textContent = "window.__windowcheckInlineRan = true;";
    document.head.appendChild(script);
    seen.addedInlineScriptRan = window.__windowcheckInlineRan === true;

    const button = document.createElement("button");
    button.setAttribute("onclick", "window.__windowcheckHandlerRan = true;");
    document.body.appendChild(button);
    button.click();
    seen.inlineHandlerRan = window.__windowcheckHandlerRan === true;

    try {
      seen.evalRan = (0, eval)("1 + 1") === 2;
    } catch {
      seen.evalRan = false;
    }
    try {
      seen.functionConstructorRan = new Function("return 2")() === 2;
    } catch {
      seen.functionConstructorRan = false;
    }

    // Styles.
    const colourOf = (element) => getComputedStyle(element).color;
    const styled = document.createElement("p");
    styled.setAttribute("style", "color: rgb(1, 2, 3)");
    document.body.appendChild(styled);
    seen.styleAttributeApplied = colourOf(styled) === "rgb(1, 2, 3)";

    const sheet = document.createElement("style");
    sheet.textContent = "#windowcheck-styled { color: rgb(4, 5, 6); }";
    document.head.appendChild(sheet);
    const target = document.createElement("p");
    target.id = "windowcheck-styled";
    document.body.appendChild(target);
    seen.styleElementApplied = colourOf(target) === "rgb(4, 5, 6)";

    // Frames. A frame could reach the calls bound to the window, so none may load.
    const frameShowsThePage = async (prepare) => {
      const frame = document.createElement("iframe");
      prepare(frame);
      document.body.appendChild(frame);
      await wait(1200);
      try {
        return Boolean(frame.contentDocument?.getElementById("root"));
      } catch {
        return false;
      }
    };
    seen.frameOfTheAppLoaded = await frameShowsThePage((frame) => {
      frame.src = "/index.html";
    });
    seen.dataFrameAdded = await frameShowsThePage((frame) => {
      frame.src = "data:text/html,<div id='root'>x</div>";
    });
    seen.blobFrameLoaded = await frameShowsThePage((frame) => {
      frame.src = URL.createObjectURL(new Blob(["<div id='root'>x</div>"], { type: "text/html" }));
    });
    window.__windowcheckFrameScriptRan = false;
    await frameShowsThePage((frame) => {
      frame.srcdoc =
        "<div id='root'>x</div><script>parent.__windowcheckFrameScriptRan = true;<\/script>" +
        "<img src='/missing.png' onerror='parent.__windowcheckFrameScriptRan = true'>";
    });
    seen.scriptInAnInlineFrameRan = window.__windowcheckFrameScriptRan === true;

    const object = document.createElement("object");
    object.data = "/index.html";
    document.body.appendChild(object);
    await wait(600);
    try {
      seen.objectLoaded = Boolean(object.contentDocument?.getElementById("root"));
    } catch {
      seen.objectLoaded = false;
    }

    // Another origin. Port 9 on this machine answers nothing, so no request
    // leaves the machine even if the policy were missing.
    try {
      await fetch("http://127.0.0.1:9/windowcheck");
      seen.fetchToAnotherOrigin = "answered";
    } catch {
      seen.fetchToAnotherOrigin = "failed";
    }
    const image = new Image();
    image.src = "http://127.0.0.1:9/windowcheck.png";
    document.body.appendChild(image);

    // Links. The window never follows one.
    const click = (address) => {
      const link = document.createElement("a");
      link.setAttribute("href", address);
      link.textContent = "windowcheck";
      document.body.appendChild(link);
      link.click();
    };
    click("https://windowcheck.invalid/opened?from=link");
    click("file:///windowcheck/refused");
    click("http://windowcheck.invalid/refused");
    click("/windowcheck/elsewhere");

    // A form posted to another origin.
    const form = document.createElement("form");
    form.action = "http://127.0.0.1:9/windowcheck-form";
    form.method = "post";
    document.body.appendChild(form);
    form.submit();

    await wait(1500);
    seen.endAddress = window.location.href;
    seen.violations = violations;
    post("result", seen);
  } catch (error) {
    post("error", String(error) + "\n" + String(error?.stack ?? ""));
  }
})();
