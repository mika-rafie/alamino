// The window check's probe. The check program runs this inside the real page
// of the real window, then reads the answer it posts back.
//
// It adds, on purpose, the things the window's policy must refuse, and reports
// what happened to each. The check program replaces the two placeholders below:
// the text the interface must show, and whether this build serves the
// interface with its policy.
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
    const policyEnforced = __POLICY_ENFORCED__;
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

    // Markdown from outside, drawn by the app's own component (Markdown.tsx),
    // which the check serves beside the page. The text tries a script, event
    // handlers, inline style, remote images, frames, an object, a form and
    // links of every kind of address. This comes first, so every violation
    // raised until it ends is one the drawn text caused.
    post("stage", "the Markdown of the text");
    const markdown = await import("/windowcheck/markdown.js");
    const markdownFrom = violations.length;
    const drawn = document.createElement("div");
    document.body.appendChild(drawn);
    const askedToOpen = [];
    markdown.drawMarkdown(drawn, markdown.hostileMarkdown, (address) => askedToOpen.push(address));
    for (const element of drawn.querySelectorAll("*")) {
      element.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
    }
    for (const link of drawn.querySelectorAll("a, [role=link]")) {
      link.click();
    }
    await wait(1500);
    const styledByTheText = (root) =>
      [...root.querySelectorAll("*")].some((element) => getComputedStyle(element).color === "rgb(7, 8, 9)");
    const loadedByTheText = () =>
      performance
        .getEntriesByType("resource")
        .map((entry) => entry.name)
        .filter((name) => /markdown-raw|markdown-image|markdown\.png|x\.css|markdown-form/.test(name));
    seen.markdownDrawn = drawn.querySelector("h1")?.textContent === "A change";
    seen.markdownOutside = markdown.outsideTheAllowList(drawn).slice(0, 20);
    seen.markdownShowsItsMarkup =
      drawn.textContent.includes("<script>window.") && drawn.textContent.includes('<iframe src="/index.html">');
    seen.markdownRan = window[markdown.ranFlag] !== undefined;
    seen.markdownStyled = styledByTheText(drawn);
    seen.markdownLoaded = loadedByTheText();
    seen.markdownViolations = violations.slice(markdownFrom).map((v) => v.directive + " " + v.blocked);
    seen.markdownAskedToOpen = askedToOpen;
    seen.markdownOpenable = markdown.openableAddresses;
    drawn.remove();

    // The lines of that text that run or apply a style, put in the page as
    // markup, as a renderer that kept its HTML would. Only the policy stops
    // them, so without the policy they must run and apply their style, which
    // shows that the readings above can see what they look for on this
    // webview. They load no page of their own: the whole text as markup, with
    // its frames of the app, stops the page answering on some webviews.
    post("stage", "the markup of the text");
    const markup = document.createElement("div");
    document.body.appendChild(markup);
    markup.appendChild(document.createRange().createContextualFragment(markdown.hostileMarkup));
    await wait(1500);
    seen.markupRan = window[markdown.ranFlag] !== undefined;
    seen.markupStyled = styledByTheText(markup);
    markup.remove();

    // Scripts.
    post("stage", "scripts, styles and frames");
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
    const frameLoads = async (prepare, loaded) => {
      const frame = document.createElement("iframe");
      prepare(frame);
      document.body.appendChild(frame);
      await wait(1200);
      try {
        return Boolean(loaded(frame));
      } catch {
        return false;
      }
    };
    const showsThePage = (frame) => frame.contentDocument?.getElementById("root");
    seen.frameOfTheAppLoaded = await frameLoads((frame) => {
      frame.src = "/index.html";
    }, showsThePage);
    // A data: frame is another origin, so its document cannot be read, and not
    // every webview reports that it was refused. How many frames a window holds
    // can be read from any origin, so this document holds one frame, and
    // counting it shows that the document loaded.
    seen.dataFrameLoaded = await frameLoads(
      (frame) => {
        frame.src = "data:text/html,<iframe></iframe>";
      },
      (frame) => frame.contentWindow.length > 0,
    );
    seen.blobFrameLoaded = await frameLoads((frame) => {
      frame.src = URL.createObjectURL(new Blob(["<div id='root'>x</div>"], { type: "text/html" }));
    }, showsThePage);
    window.__windowcheckFrameScriptRan = false;
    await frameLoads(
      (frame) => {
        frame.srcdoc =
          "<div id='root'>x</div><script>parent.__windowcheckFrameScriptRan = true;<\/script>" +
          "<img src='/missing.png' onerror='parent.__windowcheckFrameScriptRan = true'>";
      },
      () => true,
    );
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
    post("stage", "links and forms");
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

    // A form posted to another origin. The first one is aimed at a frame, so
    // that without the policy it leaves the window where it is and the probe
    // can still answer. The second one is aimed at the window itself, which is
    // what a form in the interface would do. It is left out without the policy,
    // where it would take the window away and the answer with it.
    const postForm = (target) => {
      const form = document.createElement("form");
      form.action = "http://127.0.0.1:9/windowcheck-form";
      form.method = "post";
      if (target !== "") {
        form.target = target;
      }
      document.body.appendChild(form);
      form.submit();
    };
    const formFrame = document.createElement("iframe");
    formFrame.name = "windowcheck-form-frame";
    document.body.appendChild(formFrame);
    postForm(formFrame.name);
    if (policyEnforced) {
      postForm("");
    }

    await wait(1500);
    seen.endAddress = window.location.href;
    seen.violations = violations;
    post("result", seen);
  } catch (error) {
    post("error", String(error) + "\n" + String(error?.stack ?? ""));
  }
})();
