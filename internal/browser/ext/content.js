// Обвязка content-скрипта: транспорт к фоновому скрипту расширения
// (Windows — bg.js поверх локального моста, Android — bg-native.js поверх
// runtime.sendNativeMessage). Логика разметки — в availability-core.js.
(function () {
  "use strict";
  if (typeof location === "undefined" || !/^https?:$/.test(location.protocol)) return;
  var core = typeof MRAvailability !== "undefined" ? MRAvailability : null;
  if (!core || typeof browser === "undefined" || !browser.runtime) return;

  function send(message) {
    var payload = Object.assign({ type: "mr-availability" }, message);
    try {
      return Promise.resolve(browser.runtime.sendMessage(payload)).catch(function () {
        return null;
      });
    } catch (e) {
      return Promise.resolve(null);
    }
  }

  core.startContentScript({
    document: document,
    window: window,
    location: location,
    send: send,
    interval: 1000,
  });
})();
