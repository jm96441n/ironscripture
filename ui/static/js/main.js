// Wait for DOM content to be fully loaded before accessing elements
document.addEventListener('DOMContentLoaded', () => {
  const shareButton = document.querySelector('.share-button')
  const shareAsImageButton = document.querySelector('.share-as-image-button')
  const shareDialog = document.querySelector('.share-dialog')
  const closeDialogButton = document.querySelector('.close-dialog')
  const downloadImageButton = document.querySelector('.download-image')
  const shareImageButton = document.querySelector('.share-image')
  const imagePreview = document.querySelector('.image-preview')
  const toast = document.querySelector('.toast')
  const toastMessage = document.querySelector('.toast-message')
  let canvasRef = null

  if (shareButton) {
    shareButton.addEventListener('click', async (event) => {
      // Prevent default link navigation
      event.preventDefault()

      // Get the current verse content
      const verseTitle = document.querySelector(
        '.daily-verse-chapter'
      ).textContent
      const verseContent = document
        .querySelector('.daily-verse-content')
        .textContent.trim()

      // Prepare share data
      const shareData = {
        title: 'The Iron Scripture',
        text: `${verseTitle}\n\n${verseContent}\n\n#TheIronScripture`,
        url: window.location.href,
      }

      // Use the Web Share API if available
      if (navigator.share) {
        try {
          await navigator.share(shareData)
          console.log('Verse shared successfully')
        } catch (err) {
          console.log('Error sharing:', err)
          // Fall back to clipboard copy if sharing fails
          fallbackShare(shareData)
        }
      } else {
        // Fall back to clipboard copy for browsers without share API
        fallbackShare(shareData)
      }
    })
  }

  // Removed duplicate event listener for shareButton

  // Show toast notification
  function showToast(message, type = 'success') {
    toastMessage.textContent = message
    toast.className = `toast ${type}`
    toast.style.display = 'flex'

    setTimeout(() => {
      toast.style.display = 'none'
    }, 3000)
  }

  // Fallback function to copy text to clipboard
  function fallbackShare(shareData) {
    // Create a textarea to copy text
    const textarea = document.createElement('textarea')
    textarea.value = `${shareData.text}\n${shareData.url}`
    textarea.style.position = 'fixed'
    document.body.appendChild(textarea)
    textarea.select()

    try {
      document.execCommand('copy')
      alert('Verse copied to clipboard!')
    } catch (err) {
      console.error('Failed to copy:', err)
      alert('Could not share verse. Please try again.')
    }

    document.body.removeChild(textarea)
  }

  // Image generation and sharing
  let verseBlobUrl = null

  if (shareAsImageButton) {
    shareAsImageButton.addEventListener('click', async (event) => {
      // Prevent default link navigation
      event.preventDefault()

      await generateVerseImage()
      shareDialog.style.display = 'flex'
    })
  }

  closeDialogButton.addEventListener('click', () => {
    shareDialog.style.display = 'none'
  })

  // Generate verse image
  async function generateVerseImage() {
    // Prepare the hidden element for capturing
    const verseForImage = document.getElementById('verseForImage')
    const dateEl = verseForImage.querySelector('.daily-verse-date')
    const chapterEl = verseForImage.querySelector('.daily-verse-chapter')
    const contentEl = verseForImage.querySelector('.daily-verse-content')

    // Clone the text from the actual verse element
    dateEl.textContent = document.getElementById('verseDate').textContent
    chapterEl.textContent = document.getElementById('verseChapter').textContent
    contentEl.textContent = document.getElementById('verseContent').textContent

    // Make the hidden element visible temporarily for html2canvas
    verseForImage.style.top = '0'
    verseForImage.style.left = '0'
    verseForImage.style.position = 'fixed'
    verseForImage.style.zIndex = '-1'

    try {
      // Use html2canvas to create an image
      const canvas = await html2canvas(verseForImage, {
        backgroundColor: '#1E1E1E',
        scale: 2, // Higher resolution
        logging: false,
        useCORS: true,
      })

      canvasRef = canvas

      // Convert canvas to blob
      canvas.toBlob((blob) => {
        // Create object URL from blob
        if (verseBlobUrl) {
          URL.revokeObjectURL(verseBlobUrl)
        }
        verseBlobUrl = URL.createObjectURL(blob)

        // Update image preview
        imagePreview.src = verseBlobUrl
      }, 'image/png')
    } catch (err) {
      console.error('Error generating image:', err)
      alert('Could not generate image. Please try again.')
    } finally {
      // Hide the element again
      verseForImage.style.top = '-9999px'
      verseForImage.style.left = '-9999px'
    }
  }

  // Download image function
  downloadImageButton.addEventListener('click', () => {
    if (!verseBlobUrl) return

    const downloadLink = document.createElement('a')
    downloadLink.href = verseBlobUrl
    downloadLink.download = 'iron-scripture-verse.png'
    document.body.appendChild(downloadLink)
    downloadLink.click()
    document.body.removeChild(downloadLink)
  })

  // Share image function
  shareImageButton.addEventListener('click', async () => {
    if (!verseBlobUrl) return

    // Fetch the blob from the object URL
    const response = await fetch(verseBlobUrl)
    const blob = await response.blob()

    // Check if Web Share API supports sharing files
    if (navigator.share && navigator.canShare) {
      const shareData = {
        title: 'Iron Scripture Verse',
        files: [
          new File([blob], 'iron-scripture-verse.png', { type: 'image/png' }),
        ],
      }

      if (navigator.canShare(shareData)) {
        try {
          await navigator.share(shareData)
          console.log('Image shared successfully')
          shareDialog.style.display = 'none'
        } catch (err) {
          console.error('Error sharing image:', err)
          // If sharing fails, offer download instead
          downloadImageButton.click()
        }
      } else {
        // If sharing files is not supported, offer download instead
        copyToClipboard()
      }
    } else {
      // If Web Share API is not available, offer download instead
      copyToClipboard()
    }
  })

  function copyToClipboard() {
    try {
      // Try the modern Clipboard API first
      if (navigator.clipboard && navigator.clipboard.write) {
        canvasRef.toBlob(async (blob) => {
          try {
            const item = new ClipboardItem({ 'image/png': blob })
            await navigator.clipboard.write([item])
            showToast('Image copied to clipboard!', 'success')
            shareDialog.style.display = 'none'
          } catch (err) {
            console.error('Error using Clipboard API:', err)
            fallbackClipboardCopy()
          }
        })
      } else {
        fallbackClipboardCopy()
      }
    } catch (err) {
      console.error('Error copying to clipboard:', err)
      fallbackClipboardCopy()
    }
  }
  // Fallback for older browsers or if Clipboard API fails
  function fallbackClipboardCopy() {
    try {
      // Try the deprecated execCommand method
      const img = document.createElement('img')
      img.src = verseBlobUrl
      img.style.position = 'absolute'
      img.style.left = '-9999px'

      document.body.appendChild(img)

      // Create a range and selection
      const range = document.createRange()
      range.selectNode(img)
      const selection = window.getSelection()
      selection.removeAllRanges()
      selection.addRange(range)

      const successful = document.execCommand('copy')
      if (successful) {
        showToast('Image copied to clipboard!', 'success')
        shareDialog.style.display = 'none'
      } else {
        showToast('Could not copy image. Try downloading instead.', 'error')
      }

      // Clean up
      selection.removeAllRanges()
      document.body.removeChild(img)
    } catch (err) {
      console.error('Fallback clipboard copy failed:', err)
      showToast('Could not copy image. Try downloading instead.', 'error')
    }
  }
})
