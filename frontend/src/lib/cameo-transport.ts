import { requireCameo } from './cameo-protocol.ts';

// MIT transport handshake/chunk pacing: bob-takuya/cameo-cut e09d1412d51dda80dd7e66995333c7d6b5668d17/src/device/bluetooth.py.
// UUID and separate control/read stream wire facts cross-checked against
// inkscape-silhouette bd63aa85efcfdb37e4a62aeb8c2a3b007bcd3025/silhouette/BLETransport.py.
// This is an independent Web Bluetooth implementation; no retry/fallback writes.
export const CAMEO_SERVICE = 'e2088282-4fde-42f9-bb22-6ec3c7ed8f91';
export const CAMEO_WRITE = '6d92661d-f429-4d67-929b-28e7a9780912';
export const CAMEO_READ = '8dcf199a-30e7-4bd4-beb6-beb57dca866c';
export const CAMEO_CONTROL = '61490654-b5b4-458c-a867-9e15bc1471e0';
export interface CameoCharacteristic extends EventTarget {
  value?: DataView;
  properties: { write: boolean; indicate?: boolean; notify?: boolean };
  startNotifications(): Promise<unknown>;
  writeValueWithResponse(value: Uint8Array): Promise<unknown>;
}
export interface CameoGatt {
  connected: boolean; connect(): Promise<CameoGatt>; disconnect(): void;
  getPrimaryService(uuid: string): Promise<{ getCharacteristic(uuid: string): Promise<CameoCharacteristic> }>;
}
export interface CameoPeripheral extends EventTarget { id: string; name?: string; gatt?: CameoGatt }
export interface CameoBluetooth { requestDevice(options: { filters: Array<{ namePrefix: string }>; optionalServices: string[] }): Promise<CameoPeripheral> }
interface Reply { resolve(value: string): void; reject(reason: Error): void }
export class CameoTransport {
  private peripheral: CameoPeripheral;
  private stopped = false;
  private rejectStop!: (reason: Error) => void;
  private stopPromise: Promise<never>;
  private writeChar: CameoCharacteristic | null = null;
  private readChar: CameoCharacteristic | null = null;
  private controlChar: CameoCharacteristic | null = null;
  private incoming: number[] = [];
  private controlBytes = 0;
  private reply: Reply | null = null;
  private initializing = true;
  private operation = false;
  private onStop: () => void;
  constructor(peripheral: CameoPeripheral, onStop: () => void) {
    this.peripheral = peripheral; this.onStop = onStop;
    const stopped = Promise.withResolvers<never>();
    this.stopPromise = stopped.promise; this.rejectStop = stopped.reject;
    void this.stopPromise.catch(() => {});
    peripheral.addEventListener('gattserverdisconnected', this.disconnected);
  }
  get connected(): boolean { return !this.stopped && !!this.peripheral.gatt?.connected; }
  private disconnected = () => this.close(new Error('Cutter disconnected; buffered motion may still continue'));
  close(reason = new Error('Cutter session stopped; buffered motion may still continue')): void {
    if (this.stopped) return;
    this.stopped = true;
    this.rejectStop(reason); this.reply?.reject(reason); this.reply = null;
    this.readChar?.removeEventListener('characteristicvaluechanged', this.readNotification);
    this.controlChar?.removeEventListener('characteristicvaluechanged', this.controlNotification);
    this.peripheral.removeEventListener('gattserverdisconnected', this.disconnected);
    try { this.peripheral.gatt?.disconnect(); } catch { /* local poison remains authoritative */ }
    this.onStop();
  }
  private assertLive(): void { requireCameo(!this.stopped, 'Cutter session is poisoned; reconnect explicitly'); }
  private async bounded<T>(action: () => Promise<T>, timeout = 10000): Promise<T> {
    this.assertLive();
    const timed = Promise.withResolvers<never>();
    const timer = setTimeout(() => timed.reject(new Error('Cutter operation timed out; outcome uncertain')), timeout);
    try {
      const value = await Promise.race([action(), timed.promise, this.stopPromise]);
      this.assertLive(); return value;
    } catch (error) {
      this.close(error instanceof Error ? error : new Error('Cutter operation failed'));
      throw error;
    } finally { clearTimeout(timer); }
  }
  async open(): Promise<void> {
    try {
      requireCameo(this.peripheral.gatt, 'Selected device has no GATT server');
      const server = await this.bounded(() => this.peripheral.gatt!.connect(), 20000);
      const service = await this.bounded(() => server.getPrimaryService(CAMEO_SERVICE));
      this.controlChar = await this.bounded(() => service.getCharacteristic(CAMEO_CONTROL));
      this.readChar = await this.bounded(() => service.getCharacteristic(CAMEO_READ));
      this.writeChar = await this.bounded(() => service.getCharacteristic(CAMEO_WRITE));
      for (const char of [this.controlChar, this.readChar, this.writeChar]) requireCameo(char.properties.write && typeof char.writeValueWithResponse === 'function', 'Acknowledged GATT writes are required');
      for (const [char, listener] of [[this.controlChar, this.controlNotification], [this.readChar, this.readNotification]] as const) {
        requireCameo(char.properties.indicate || char.properties.notify, 'Cutter indications are required');
        char.addEventListener('characteristicvaluechanged', listener);
        await this.bounded(() => char.startNotifications());
      }
      for (const char of [this.controlChar, this.readChar, this.writeChar]) await this.bounded(() => char.writeValueWithResponse(new Uint8Array([0x1b, 0x04])));
      await this.pause(1000);
      this.incoming = []; this.initializing = false;
    } catch (error) { this.close(); throw error; }
  }
  private controlNotification = (event: Event): void => {
    // Movement indications are NOT query responses. Bound fragmented control
    // frames too, but do not use unsolicited ready as proof of completion.
    const value = (event.target as CameoCharacteristic).value;
    if (!value) return;
    for (let i = 0; i < value.byteLength; i++) {
      if (value.getUint8(i) === 3) this.controlBytes = 0;
      else if (++this.controlBytes > 96) { this.close(new Error('Oversized cutter control frame')); return; }
    }
  };
  private readNotification = (event: Event): void => {
    const value = (event.target as CameoCharacteristic).value;
    if (!value || this.initializing || this.stopped) return;
    for (let i = 0; i < value.byteLength; i++) {
      const byte = value.getUint8(i);
      if (!this.reply) { this.close(new Error('Unexpected cutter reply; refusing ambiguous stream')); return; }
      if (byte === 3) {
        const receiver = this.reply; this.reply = null;
        const text = String.fromCharCode(...this.incoming); this.incoming = [];
        receiver.resolve(text);
      } else {
        if (byte < 32 || byte > 126 || this.incoming.length >= 96) { this.close(new Error('Malformed or oversized cutter reply')); return; }
        this.incoming.push(byte);
      }
    }
  };
  async pause(milliseconds: number): Promise<void> {
    await this.bounded(() => {
      const delay = Promise.withResolvers<void>();
      setTimeout(delay.resolve, milliseconds);
      return delay.promise;
    }, milliseconds + 1000);
  }
  private async serial<T>(action: () => Promise<T>): Promise<T> {
    this.assertLive(); requireCameo(!this.operation, 'Concurrent cutter commands are forbidden');
    this.operation = true;
    try { return await action(); } catch (error) { this.close(); throw error; } finally { this.operation = false; }
  }
  private async write(bytes: Uint8Array): Promise<void> {
    requireCameo(this.writeChar && this.connected, 'No connected cutter transport');
    for (let offset = 0; offset < bytes.length; offset += 20) {
      const chunk = bytes.slice(offset, offset + 20);
      await this.bounded(() => this.writeChar!.writeValueWithResponse(chunk));
      await this.pause(20);
    }
  }
  async command(command: string): Promise<void> {
    requireCameo(/^[\x20-\x7e]{1,96}$/.test(command), 'Invalid GPGL command');
    await this.serial(() => this.write(new TextEncoder().encode(command + '\x03')));
  }
  async query(command: 'firmware' | 'status' | 'tool'): Promise<string> {
    return this.serial(async () => {
      requireCameo(!this.reply && this.incoming.length === 0, 'Ambiguous pending cutter reply');
      const receiver = Promise.withResolvers<string>();
      const response = receiver.promise;
      this.reply = { resolve: receiver.resolve, reject: receiver.reject };
      // Receiver is installed BEFORE the write: indications may beat the ATT ACK.
      void response.catch(() => {});
      try {
        const bytes = command === 'firmware' ? new Uint8Array([70, 71, 3]) : new Uint8Array([27, command === 'status' ? 5 : 21]);
        const waiting = this.bounded(() => response);
        void waiting.catch(() => {});
        await this.write(bytes);
        return await waiting;
      } finally { this.reply = null; }
    });
  }
  async ready(timeout = 900000): Promise<void> {
    try {
      const deadline = Date.now() + timeout;
      while (Date.now() < deadline) {
        const status = await this.query('status');
        if (status === '0') return;
        requireCameo(status === '1', status === '2' ? 'Mat unloaded; outcome uncertain' : 'Unknown cutter status');
        await this.pause(500);
      }
      throw new Error('Physical ready deadline expired; outcome uncertain');
    } catch (error) { this.close(); throw error; }
  }
}
