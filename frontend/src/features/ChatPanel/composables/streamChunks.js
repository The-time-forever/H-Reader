export function newStreamRequestID() {
  return Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-');
}

export function createStreamChunkBuffer() {
  let nextSequence = 0;
  const pending = new Map();

  return ({ sequence, text } = {}) => {
    if (!Number.isSafeInteger(sequence) || sequence < nextSequence ||
        typeof text !== 'string' || pending.has(sequence)) {
      return '';
    }

    pending.set(sequence, text);
    let ready = '';
    while (pending.has(nextSequence)) {
      ready += pending.get(nextSequence);
      pending.delete(nextSequence);
      nextSequence++;
    }
    return ready;
  };
}
