// The commands that set up the tutorial's folder. The versions are exact, and
// --before holds every package below them at the same day: with them the deploy
// script makes the same address from a mnemonic as the wallets. The tests here
// run the script with the explorer's own packages, so follow the whole page once
// in an empty folder before changing a version or the date.
export const installCommand = `npm init -y
npm install --save-exact --before=2027-01-01 @theqrl/hypc@0.4.0 @theqrl/web3@6.1.1 @theqrl/wallet.js@6.4.2`;

// The build on the verify form that belongs to the @theqrl/hypc version above.
export const compilerBuild = '0.4.0+commit.52ac0409.Linux.g++';

// The tutorial's deploy script, shown on the page as written. A test runs it
// against a fake node with the explorer's own @theqrl/web3.
export const deployScript = `const { Web3 } = require('@theqrl/web3');
const { MLDSA87 } = require('@theqrl/wallet.js');
const { abi, bytecode } = require('./Counter.json');

const web3 = new Web3(new Web3.providers.HttpProvider(
  'https://qrlwallet.com/api/qrl-rpc/rc1',
));

// A 34-word test mnemonic. Never hardcode one; never reuse a real wallet.
const mnemonic = process.env.MNEMONIC;
const hexseed = MLDSA87.newWalletFromMnemonic(mnemonic).getHexExtendedSeed();
const acc = web3.qrl.accounts.seedToAccount(hexseed);
web3.qrl.wallet.add(hexseed);

async function main() {
  const chainId = BigInt(await web3.qrl.getChainId());
  if (chainId !== 32382n) throw new Error('unexpected chain: ' + chainId);

  // This has to be the address your wallet shows for the same words.
  console.log('Deploying from:', acc.address);
  const balance = BigInt(await web3.qrl.getBalance(acc.address));
  if (balance === 0n) throw new Error('no test Quanta at this address');

  const deploy = new web3.qrl.Contract(abi)
    .deploy({ data: bytecode, arguments: [] });
  const estimated = await deploy.estimateGas({ from: acc.address });

  // Type 2 (EIP-1559) transaction: web3 fills maxFeePerGas and
  // maxPriorityFeePerGas from the latest block.
  const receipt = await web3.qrl.sendTransaction({
    type: '0x2',
    from: acc.address,
    data: deploy.encodeABI(),
    gas: (estimated * 12n) / 10n, // 20% headroom
  });
  console.log('Contract address:', receipt.contractAddress);
}

main().catch((e) => { console.error(e); process.exitCode = 1; });`;
