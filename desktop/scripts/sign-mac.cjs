const { signAsync } = require("@electron/osx-sign");
const { basename } = require("node:path");

const requirement =
  '=designated => identifier "com.compozy.os" and anchor apple generic' +
  " and certificate 1[field.1.2.840.113635.100.6.2.6]" +
  " and certificate leaf[field.1.2.840.113635.100.6.1.13]" +
  ' and (certificate leaf[subject.OU] = "B652LX5VLB" or certificate leaf[subject.OU] = "2TRP2P2Q2A")';

// A global mac.requirements would also bind every helper to the outer app identifier.
function bridgeOptions(options) {
  return {
    ...options,
    optionsForFile(file) {
      const defaults = options.optionsForFile(file);
      return file === options.app && basename(file) === "CompozyOS.app"
        ? { ...defaults, requirements: requirement }
        : defaults;
    },
  };
}

exports.bridgeOptions = bridgeOptions;
exports.sign = options => signAsync(bridgeOptions(options));
