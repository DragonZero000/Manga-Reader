// Фоновый скрипт встроенного расширения Android: пересылает сообщения
// content-скрипта в приложение через runtime.sendNativeMessage и
// WebExtension.MessageDelegate в Kotlin (AvailabilityBridge) → JNI в Go.
(function () {
  "use strict";
  var NATIVE_APP = "mangareader";

  function parseResponse(res) {
    if (typeof res === "string") {
      try {
        return JSON.parse(res);
      } catch (e) {
        return null;
      }
    }
    return res;
  }

  function forward(msg) {
    var payload = Object.assign({ type: "mr-availability" }, msg);
    try {
      return Promise.resolve(browser.runtime.sendNativeMessage(NATIVE_APP, payload))
        .then(function (res) {
          var out = parseResponse(res);
          // плашку текущей страницы на Android рисует нативный оверлей
          if (msg && msg.op === "state" && out && typeof out === "object") {
            out.pagePlate = false;
          }
          return out;
        })
        .catch(function () {
          return null;
        });
    } catch (e) {
      return Promise.resolve(null);
    }
  }

  browser.runtime.onMessage.addListener(function (msg) {
    if (!msg || msg.type !== "mr-availability") return undefined;
    return forward(msg);
  });
})();
